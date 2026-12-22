import { useState } from "react";
import type { FormEvent } from "react";
import { Link } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ShieldAlert } from "lucide-react";
import { request, useData } from "./api";
import type { Auth } from "./api";
import { Button, Empty, Failure, Modal, PageTitle, Panel, State, Table } from "./components/ui/primitives";
import { quantity, timestamp } from "./format";

const base="/exchanges/shark/live";

type Settings={revision:string;connection_revision:string;symbol:string;max_quantity:string;enabled:boolean};
type LiveStatus={
  settings:Settings|null;
  connection:{revision:string;check_status:string;margin_asset:string}|null;
  ready:boolean;stopped:boolean;unresolved:boolean;
};
type LiveView={available:boolean;status:LiveStatus|null};
type Order={
  request_id:string;created_at:string;state:"pending"|"unknown"|"acknowledged"|"not_sent"|"reviewed";
  exchange_id:string|null;
  exchange_status:{status:string;filledQty:string;avgPrice:string}|null;
  order:{symbol:string;side:string;quantity:string;limit_price:string;reduce_only:boolean;margin_asset:string};
};
type Ticket={
  request_id:string;settings_revision:string;symbol:string;side:string;
  quantity:string;limit_price:string;reduce_only:boolean;confirm:boolean;
};
const states={pending:"Awaiting result",unknown:"Check in Shark",acknowledged:"Acknowledged",not_sent:"Not sent",reviewed:"Reviewed by operator"};

export function SharkLive({auth,aal}:{auth:Auth;aal:string}) {
  const qc=useQueryClient();
  const view=useData<LiveView>(base,auth);
  const list=useData<Order[]>(base+"/orders",auth);
  const [activation,setActivation]=useState<{connection:string;settings:string}|null>(null);
  const [ticket,setTicket]=useState<Ticket|null>(null);
  const [recover,setRecover]=useState<Order|null>(null);
  const [notice,setNotice]=useState("");
  const s=view.data?.status;
  const settings=s?.settings;
  const connection=s?.connection;
  const hasMfa=aal==="aal2";
  const canEnable=!!(view.data?.available&&connection?.check_status==="verified"&&hasMfa&&!s?.stopped&&!s?.unresolved);
  const canSubmit=!!(view.data?.available&&s?.ready&&settings&&hasMfa);
  const sync=()=>qc.invalidateQueries({queryKey:["data",auth.org]});
  const controls=useMutation({
    mutationFn:({action,body}:{action:"enable"|"disable";body?:Record<string,string|boolean>})=>
      request(base+"/"+action,auth,{method:"POST",body:body?JSON.stringify(body):undefined,redirect:"error"}),
    onSuccess:(_,v)=>{setActivation(null);setNotice(v.action==="enable"?"Live trading enabled for the approved contract.":"New live submissions disabled.");return sync();},
  });
  const place=useMutation({
    mutationFn:(chosen:Ticket)=>request<Order>(base+"/orders",auth,{method:"POST",body:JSON.stringify(chosen),redirect:"error"}),
    onSuccess:(order)=>{
      setNotice(order.state==="unknown"||order.state==="pending"?
        "The submission outcome needs confirmation in Shark. Keep this attempt for reconciliation.":order.state==="acknowledged"?
        "Shark acknowledged the order. Refresh its status for fill information.":"The attempt was recorded in live order history.");
      setTicket(null);
      return sync();
    },
    onError:()=>{void sync();},
  });
  const update=useMutation({
    mutationFn:({order,action}:{order:Order;action:"refresh"|"review"})=>
      request(base+"/orders/"+order.request_id+"/"+action,auth,{
        method:"POST",body:action==="review"?JSON.stringify({confirm:true}):undefined,redirect:"error",
      }),
    onSuccess:(_,v)=>{setRecover(null);setNotice(v.action==="review"?"Operator review recorded.":"Shark order status refreshed.");return sync();},
  });
  function enable(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!activation||!canEnable) return;
    const fields=new FormData(e.currentTarget);
    controls.mutate({action:"enable",body:{
      connection_revision:activation.connection,settings_revision:activation.settings,
      symbol:String(fields.get("symbol")??"").trim().toUpperCase(),max_quantity:String(fields.get("max_quantity")??"").trim(),confirm:fields.has("confirm"),
    }});
  }
  function prepare(e:FormEvent<HTMLFormElement>) {
    e.preventDefault();
    if (!canSubmit||!settings) return;
    const fields=new FormData(e.currentTarget);
    place.reset();
    setNotice("");
    setTicket({
      request_id:crypto.randomUUID(),settings_revision:settings.revision,symbol:settings.symbol,
      side:String(fields.get("side")??""),quantity:String(fields.get("quantity")??"").trim(),
      limit_price:String(fields.get("price")??"").trim(),reduce_only:fields.has("reduce_only"),confirm:true,
    });
  }
  const stale=!!ticket&&ticket.settings_revision!==settings?.revision;
  const controlsReady=view.data?.available&&hasMfa;
  return <>
    <PageTitle title="Shark live trading" detail="Manually submit limit orders to your connected Shark futures account."
      action={<State label={s?.ready?"Live enabled":"Live disabled"} tone={s?.ready?"warn":"neutral"}/>}/>
    <Failure error={view.error||list.error||(!activation?controls.error:null)||(!recover?update.error:null)}/>
    {notice&&<p className="muted" role="status">{notice}</p>}
    <div className="settings-grid">
      <Panel title="Live account and limits" detail="Each ticket requires a fresh confirmation.">
        <div className="padded form-stack">
          {view.data&&!view.data.available?<p className="muted">Live routing is disabled on this server. Enable SHARK_LIVE_ENABLED in the configured deployment.</p>:
            !hasMfa?<Link className="button button-secondary" to="/settings">Complete MFA in Settings</Link>:
            connection?.check_status!=="verified"?<Link className="button button-secondary" to="/exchanges">Verify Shark account</Link>:null}
          {s?.stopped&&<p className="failure">The workspace emergency stop is active.</p>}
          {s?.unresolved&&<p className="failure">Review the unresolved attempt in Shark to resume new submissions.</p>}
          <dl className="detail-list">
            <div><dt>Margin asset</dt><dd>{connection?.margin_asset??"—"}</dd></div>
            <div><dt>Enabled contract</dt><dd>{settings?.symbol??"—"}</dd></div>
            <div><dt>Maximum quantity per order</dt><dd>{quantity(settings?.max_quantity)}</dd></div>
          </dl>
          <div className="actions">
            {canEnable&&!s?.ready&&connection&&<Button variant="primary" onClick={()=>{controls.reset();setActivation({connection:connection.revision,settings:settings?.revision??""});}}>Enable live trading</Button>}
            {settings?.enabled&&hasMfa&&<Button variant="danger" disabled={controls.isPending} onClick={()=>controls.mutate({action:"disable"})}>Disable live submissions</Button>}
          </div>
        </div>
      </Panel>
      <Panel title="Limit order" detail={settings?.symbol??"Enable a contract to prepare a live order."}>
        {canSubmit?<form className="padded form-stack" onSubmit={prepare}>
          <div className="field-grid">
            <label>Side<select name="side" aria-label="Side" required defaultValue=""><option value="" disabled>Choose side</option><option value="BUY">Buy</option><option value="SELL">Sell</option></select></label>
            <label>Shark quantity<input name="quantity" inputMode="decimal" maxLength={37} pattern="[0-9]{1,18}([.][0-9]{1,18})?" required/></label>
            <label>Limit price<input name="price" inputMode="decimal" maxLength={37} pattern="[0-9]{1,18}([.][0-9]{1,18})?" required/></label>
          </div>
          <label className="switch-row"><span>Reduce only</span><input type="checkbox" name="reduce_only"/></label>
          <p className="muted">Shark uses the leverage and margin settings on your exchange account.</p>
          <Button type="submit" variant="primary">Review live order</Button>
        </form>:<Empty>Activate live trading and clear any unresolved attempts to open the ticket.</Empty>}
      </Panel>
    </div>
    <Panel title="Live order history" detail="Recent submissions made from this workspace.">
      {list.data?.length?<Table columns={["Time (IST)","Contract","Side","Quantity","Limit","State","Exchange ID","Actions"]}>
        {list.data.map((o)=><tr key={o.request_id}>
          <td>{timestamp(o.created_at)}</td><td>{o.order.symbol}</td><td>{o.order.side}{o.order.reduce_only&&<small>Reduce only</small>}</td>
          <td>{quantity(o.order.quantity)}</td><td>{quantity(o.order.limit_price)}</td>
          <td><State label={o.exchange_status?.status??states[o.state]} tone={o.state==="unknown"||o.state==="pending"?"warn":undefined}/>
          {o.exchange_status&&<small>Filled {quantity(o.exchange_status.filledQty)}</small>}</td>
          <td>{o.exchange_id??"—"}</td>
          <td>{hasMfa&&o.exchange_id&&<Button disabled={update.isPending} onClick={()=>update.mutate({order:o,action:"refresh"})}>Refresh status</Button>}
            {hasMfa&&(o.state==="unknown"||o.state==="pending")&&<Button onClick={()=>{update.reset();setRecover(o);}}>Record Shark review</Button>}</td>
        </tr>)}
      </Table>:<Empty>No live order attempts in this workspace.</Empty>}
    </Panel>
    <Modal title="Enable live Shark trading" description="Approve one futures contract and a per-order quantity limit. Use a trade-enabled Shark API key."
      open={!!activation} onOpenChange={(open)=>{if(!open&&!controls.isPending)setActivation(null);}}>
      <form className="form-stack" onSubmit={enable}>
        <label>Shark contract<input name="symbol" placeholder="BTCUSDT" required maxLength={24} pattern="[A-Za-z0-9]{3,24}" defaultValue={settings?.symbol}/></label>
        <label>Maximum quantity per order<input name="max_quantity" inputMode="decimal" maxLength={37} pattern="[0-9]{1,18}([.][0-9]{1,18})?" required defaultValue={quantity(settings?.max_quantity)==="—"?"":quantity(settings?.max_quantity)}/></label>
        <label className="switch-row"><span>I authorize live Shark orders that I confirm in this workspace.</span><input type="checkbox" name="confirm" required/></label>
        <Failure error={controls.error}/>
        <Button type="submit" variant="danger" disabled={controls.isPending||!controlsReady}>Enable live trading</Button>
      </form>
    </Modal>
    <Modal title="Confirm live Shark order" description={ticket?`${ticket.side} ${ticket.quantity} ${ticket.symbol} at a limit of ${ticket.limit_price}. ${ticket.reduce_only?"Reduce only. ":""}This uses real funds.`:""}
      open={!!ticket} onOpenChange={(open)=>{if(!open&&!place.isPending)setTicket(null);}}>
      <Failure error={place.error}/>
      {stale&&<p className="failure">The live settings changed. Open a fresh order review.</p>}
      <div className="modal-actions"><Button disabled={place.isPending} onClick={()=>setTicket(null)}>Go back</Button>
        <Button variant="danger" disabled={place.isPending||!ticket||stale||(!canSubmit&&!place.isError)} onClick={()=>ticket&&place.mutate(ticket)}><ShieldAlert size={16}/>Submit live order</Button></div>
    </Modal>
    <Modal title="Record review in Shark" description="Confirm only after checking this attempt directly in the connected exchange account. This clears the submission hold and records your review."
      open={!!recover} onOpenChange={(open)=>{if(!open&&!update.isPending)setRecover(null);}}>
      <Failure error={update.error}/>
      <div className="modal-actions"><Button disabled={update.isPending} onClick={()=>setRecover(null)}>Cancel</Button>
        <Button variant="primary" disabled={update.isPending} onClick={()=>recover&&update.mutate({order:recover,action:"review"})}>I checked this attempt in Shark</Button></div>
    </Modal>
  </>;
}
