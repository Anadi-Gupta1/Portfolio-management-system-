import { useState } from "react";
import type { FormEvent } from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ExternalLink, KeyRound, RefreshCw, Unplug } from "lucide-react";
import { APIError, request, useData } from "./api";
import type { Auth, Mode } from "./api";
import { Button, Failure, Modal, Panel, State } from "./components/ui/primitives";
import { timestamp } from "./format";

type Connection = {
  revision:string;
  margin_asset:string;
  verified_at:string;
  checked_at:string;
  check_status:"verified"|"rejected"|"unavailable";
  wallet_balance?:string|null;
  margin_balance?:string|null;
};
type ConnectionStatus={ enabled:boolean; connection:Connection|null };

export function SharkConnectionPanel({auth,master,mode,aal,account}:{auth:Auth;master:boolean;mode:Mode;aal:string;account?:string}) {
  const route=account?"/accounts/"+account+"/shark":"/exchanges/shark/connection";
  const canManage=account?!master:master;
  const qc=useQueryClient();
  const status=useData<ConnectionStatus>(route,auth,(master||!!account)&&mode==="paper");
  const connection=status.data?.connection;
  const ready=canManage&&mode==="paper"&&status.data?.enabled&&window.isSecureContext;
  const [dialog,setDialog]=useState<"connect"|"disconnect"|null>(null);
  const [targetRevision,setTargetRevision]=useState("");
  const [pending,setPending]=useState(false);
  const [error,setError]=useState<Error|null>(null);
  const [notice,setNotice]=useState("");
  const verified=connection?.check_status==="verified";

  function open(next:typeof dialog) {
    if (pending) return;
    setError(null);
    setNotice("");
    setTargetRevision(connection?.revision??"");
    setDialog(next);
  }
  async function change(action:"connect"|"recheck"|"disconnect",body:Record<string,string>) {
    setPending(true);
    setError(null);
    setNotice("");
    try {
      const value=await request<Connection>(action==="recheck"?route+"/recheck":route,auth,{
        method:action==="connect"?"PUT":action==="recheck"?"POST":"DELETE",
        body:JSON.stringify(body),redirect:"error",
      });
      if (action==="disconnect") {
        qc.setQueryData<ConnectionStatus>(["data",auth.org,route],{enabled:true,connection:null});
        setNotice("Shark account disconnected.");
      } else {
        qc.setQueryData<ConnectionStatus>(["data",auth.org,route],{enabled:true,connection:value});
        setNotice(value.check_status==="verified"?"Shark futures wallet verified.":value.check_status==="rejected"?
          "Shark rejected the saved credentials or margin asset. Check the key permissions or replace the credentials.":
          "Shark did not return a verifiable wallet. Check again shortly.");
      }
      setDialog(null);
      await qc.invalidateQueries({queryKey:["data",auth.org]});
    } catch(e) {
      setError(e instanceof Error?e:new Error("The Shark request failed."));
      if (e instanceof APIError && e.code==="SHARK_CONNECTION_CHANGED") void status.refetch();
    } finally {
      setPending(false);
    }
  }
  function connect(event:FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!ready || pending || aal!=="aal2") return;
    const form=event.currentTarget;
    const fields=new FormData(form);
    const input={
      revision:targetRevision,
      api_key:String(fields.get("key")??"").trim(),
      api_secret:String(fields.get("secret")??"").trim(),
      margin_asset:String(fields.get("asset")??"").trim().toUpperCase(),
    };
    form.reset();
    void change("connect",input);
  }
  return <Panel title="Shark Exchange" detail={account?"Client futures wallet":"Master futures wallet"} action={
    <State label={verified?"Wallet verified":connection?"Check needed":"Disconnected"} tone={verified?"good":connection?"warn":"neutral"}/>
  }>
    <div className="padded form-stack">
      <p>{account&&master?"Wallet status and balances come from the client's most recent check.":"Verify access to your Shark futures wallet with a read-only check."}</p>
      {connection&&<dl className="detail-list">
        <div><dt>Margin asset</dt><dd>{connection.margin_asset}</dd></div>
        <div><dt>Last verified (IST)</dt><dd>{timestamp(connection.verified_at)}</dd></div>
        <div><dt>Last checked (IST)</dt><dd>{timestamp(connection.checked_at)}</dd></div>
        {account&&verified&&<>
          <div><dt>Wallet balance</dt><dd>{connection.wallet_balance??"—"}</dd></div>
          <div><dt>Margin balance</dt><dd>{connection.margin_balance??"—"}</dd></div>
        </>}
        <div><dt>Order permissions</dt><dd>Unverified</dd></div>
      </dl>}
      <Failure error={status.error || (!dialog?error:null)}/>
      {notice&&<p role="status">{notice}</p>}
      {!canManage?<p className="muted">{account?"The client signs in to connect, recheck, or remove their credentials.":"The workspace master manages this connection."}</p>:
        mode==="demo"?<p className="muted">Use a paper workspace to connect your real Shark account.</p>:
        status.isPending?<p className="muted">Checking connection status…</p>:
        status.data&&!status.data.enabled?<p className="muted">The paper deployment needs its server-side Shark connection key before it can save credentials.</p>:
        !window.isSecureContext?<p className="muted">Open Northstar over HTTPS to enter API credentials.</p>:
        ready&&aal!=="aal2"?<Link className="button button-secondary" to="/settings">Complete MFA in Settings</Link>:
        ready&&<div className="actions">
          <Button variant="primary" disabled={pending} onClick={()=>open("connect")}><KeyRound size={16}/>{connection?"Replace credentials":"Connect Shark account"}</Button>
          {connection&&<>
            <Button disabled={pending} onClick={()=>void change("recheck",{revision:connection.revision})}><RefreshCw size={16}/>Recheck wallet</Button>
            <Button disabled={pending} onClick={()=>open("disconnect")}><Unplug size={16}/>Disconnect</Button>
          </>}
        </div>}
      {!account&&master&&mode==="paper"&&<Link className="text-link" to="/shark-live">Open Shark live trading</Link>}
      <a className="text-link" href="https://docs.sharkexchange.in/" target="_blank" rel="noreferrer">Shark API reference <ExternalLink size={13}/></a>
    </div>
    <Modal title={connection?"Replace Shark credentials":"Connect Shark account"} description={account?"Connect your Shark API key to share read-only futures wallet status and balances with the workspace master.":"Northstar verifies wallet access here. Live orders require separate activation and a trade-enabled key."}
      open={dialog==="connect"} onOpenChange={(value)=>!value&&open(null)}>
      <form className="form-stack" onSubmit={connect} autoComplete="off">
        <label>Futures margin asset<input name="asset" required maxLength={12} minLength={2} pattern="[A-Za-z0-9]{2,12}" defaultValue={connection?.margin_asset??(account?"INR":"USDT")} autoCapitalize="characters" spellCheck={false}/></label>
        <label>Shark API key<input type="password" name="key" required maxLength={512} autoComplete="off" spellCheck={false}/></label>
        <label>Shark API secret<input type="password" name="secret" required maxLength={512} autoComplete="new-password" spellCheck={false}/></label>
        <Failure error={error}/>
        <Button variant="primary" type="submit" disabled={pending}>{pending?"Verifying wallet…":"Verify and save"}</Button>
      </form>
    </Modal>
    <Modal title="Disconnect Shark account" description="Remove the saved credentials and wallet-verification status from this workspace."
      open={dialog==="disconnect"} onOpenChange={(value)=>!value&&open(null)}>
      <Failure error={error}/>
      <div className="modal-actions">
        <Button disabled={pending} onClick={()=>open(null)}>Cancel</Button>
        <Button variant="danger" disabled={pending||!targetRevision} onClick={()=>void change("disconnect",{revision:targetRevision})}>Disconnect account</Button>
      </div>
    </Modal>
  </Panel>;
}
