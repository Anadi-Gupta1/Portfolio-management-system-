import { useState } from "react";
import type { FormEvent } from "react";
import { Link, useParams } from "react-router-dom";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { ChevronRight, Plus, Power, Search, ShieldAlert } from "lucide-react";
import type { Account, Auth, Mode, Summary } from "./api";
import { request, useData } from "./api";
import { Button, Empty, Failure, Modal, PageTitle, Panel, State, Table } from "./components/ui/primitives";
import { Switch } from "./components/ui/switch";
import { SharkConnectionPanel } from "./shark-connection";
import { money, quantity } from "./format";

function useAccountPatch(auth:Auth) {
  const qc=useQueryClient();
  return useMutation({mutationFn:({id,patch}:{id:string;patch:Partial<Account>})=>request("/accounts/"+id,auth,{method:"PATCH",body:JSON.stringify(patch)}),
    onSuccess:()=>qc.invalidateQueries({queryKey:["data",auth.org]})});
}

export function Accounts({auth,master,demo,aal}:{auth:Auth;master:boolean;demo:boolean;aal:string}) {
  const {id}=useParams();
  const list=useData<Account[]>("/accounts"+(id?"?id="+id:""),auth);
  const [search,setSearch]=useState("");
  const [filter,setFilter]=useState("all");
  const [sort,setSort]=useState("name");
  const [page,setPage]=useState(0);
  const [add,setAdd]=useState(false);
  const qc=useQueryClient();
  const create=useMutation({
    mutationFn:(fields:Record<string,FormDataEntryValue>)=>request("/accounts",auth,{method:"POST",body:JSON.stringify(fields)}),
    onSuccess:()=>{setAdd(false);void qc.invalidateQueries({queryKey:["data",auth.org]});},
  });
  const rows=(list.data??[]).filter((a)=>(a.name+" "+a.id+" "+a.venue).toLowerCase().includes(search.toLowerCase()) &&
    (filter==="all" || filter==="connected" && a.connected || filter==="disconnected" && !a.connected || filter==="consent" && !a.authorized))
    .sort((a,b)=>sort==="balance"?Number(b.balance)-Number(a.balance):a.name.localeCompare(b.name));
  if (id) return <>
    <Link className="text-link back-link" to="/accounts">All accounts <ChevronRight size={14}/></Link><Failure error={list.error}/>
    {list.data?.[0] ? <AccountDetail key={id} account={list.data[0]} auth={auth} master={master} demo={demo} aal={aal}/> : <Empty>{list.isPending?"Loading account…":"Account not found."}</Empty>}
  </>;
  return <>
    <PageTitle title={master?"Client accounts":"My accounts"} detail={master?"Manage account participation, permissions, and independent limits.":"Review your exchange access and participation."}
      action={master && <div className="actions">
        <Link className="button button-secondary" to="/terminal">Trading terminal</Link>
        <Button variant="primary" onClick={()=>setAdd(true)}><Plus size={17}/>Add account</Button>
      </div>}/>
    <Panel title="Account directory" detail={`${rows.length} accounts in this view`}>
      <div className="filter-bar"><label className="search"><Search size={17}/><input aria-label="Search accounts" placeholder="Search account or exchange" value={search} onChange={(e)=>{setSearch(e.target.value);setPage(0);}} /></label>
        <select aria-label="Filter account status" value={filter} onChange={(e)=>{setFilter(e.target.value);setPage(0);}}><option value="all">All statuses</option><option value="connected">Connected</option><option value="disconnected">Disconnected</option><option value="consent">Consent required</option></select>
        <select aria-label="Sort accounts" value={sort} onChange={(e)=>{setSort(e.target.value);setPage(0);}}><option value="name">Sort by name</option><option value="balance">Highest balance</option></select></div>
      <Failure error={list.error}/>
      {rows.length ? <Table columns={["Account","Exchange","Simulator","Participation","Simulated balance",...(!demo?["Shark wallet"]:[]),"Details"]}>
        {rows.slice(page*10,page*10+10).map((a)=><tr key={a.id}><td><Link to={"/accounts/"+a.id}>{a.name}</Link><small>{a.id.slice(-8)}</small></td><td>{a.venue}</td><td><State label={a.connected?"Connected":"Disconnected"}/></td>
          <td><State label={!a.authorized?"Consent required":a.enabled?"Active":"Paused"}/></td><td>{money(a.balance)}</td>{!demo&&<td><State label={a.shark_wallet_status==="verified"?"Verified":a.shark_wallet_status?"Check needed":"Disconnected"}/></td>}<td><Link aria-label={`View ${a.name}`} to={"/accounts/"+a.id}><ChevronRight size={18}/></Link></td></tr>)}
      </Table> : <Empty>{list.isPending?"Loading accounts…":"No accounts match these filters."}</Empty>}
      {rows.length>10 && <div className="pagination"><span>Page {page+1} of {Math.ceil(rows.length/10)}</span><Button disabled={page===0} onClick={()=>setPage(page-1)}>Previous</Button><Button disabled={(page+1)*10>=rows.length} onClick={()=>setPage(page+1)}>Next</Button></div>}
    </Panel>
    <Modal title="Add client account" description="A client must grant consent before the worker accepts orders." open={add} onOpenChange={setAdd}>
      <form className="form-stack" onSubmit={(e)=>{e.preventDefault();create.mutate(Object.fromEntries(new FormData(e.currentTarget)));}}>
        <label>Display name<input name="name" maxLength={80} required/></label>
        <label>Paper venue<select name="venue"><option>Atlas Paper</option><option>Meridian Paper</option></select></label>
        <label>Client user ID<input name="owner_id" required={!demo} placeholder="Workspace member UUID" /></label>
        <Failure error={create.error}/><Button type="submit" variant="primary" disabled={create.isPending}>{create.isPending?"Adding…":"Add account"}</Button>
      </form>
    </Modal>
  </>;
}

function AccountDetail({account:a,auth,master,demo,aal}:{account:Account;auth:Auth;master:boolean;demo:boolean;aal:string}) {
  const patch=useAccountPatch(auth);
  const update=(change:Partial<Account>)=>patch.mutate({id:a.id,patch:change});
  const [edit,setEdit]=useState(false);
  return <>
    <PageTitle title={a.name} detail={`${a.venue} · ${a.id}`} action={<State label={a.connected?"Connected":"Disconnected"}/>}/>
    <div className="settings-grid">
      <Panel title="Simulated trading access" detail="Account-level controls take effect before the next submission.">
        <div className="padded form-stack">
          <div className="settings-row"><div><strong>Client authorization</strong><p className="muted">{a.authorized?"Consent granted":"Consent required"}</p></div>
            {!master && <Button onClick={()=>update({authorized:!a.authorized})} disabled={patch.isPending}>{a.authorized?"Revoke consent":"Authorize simulated trading"}</Button>}</div>
          <div className="settings-row"><div><strong>Automated trading</strong><p className="muted">{a.enabled?"Participating":"Paused"}</p></div>
            <Button onClick={()=>update({enabled:!a.enabled})} disabled={patch.isPending}>{a.enabled?"Pause":"Resume"}</Button></div>
          {(!master || demo) && <div className="settings-row"><div><strong>Exchange connection</strong><p className="muted">{a.connected?"Connected":"Disconnected"}</p></div>
            <Button onClick={()=>update({connected:!a.connected})} disabled={patch.isPending}>{a.connected?"Disconnect":"Connect simulator"}</Button></div>}
          {master && ([["copy_buy","Copy BUY"],["copy_sell","Copy SELL"],["copy_exit","Copy EXIT"]] as const).map(([field,label])=>
            <div className="switch-row" key={field}><span>{label}</span><Switch aria-label={label} checked={a[field]} disabled={patch.isPending} onCheckedChange={(checked)=>update({[field]:checked})}/></div>)}
          <Failure error={patch.error}/>
        </div>
      </Panel>
      <Panel title="Account limits" detail="Balances and orders use simulated quote currency." action={master && <Button onClick={()=>setEdit(true)}>Edit limits</Button>}>
        <dl className="padded detail-list"><div><dt>Available balance</dt><dd>{money(a.balance)}</dd></div><div><dt>Maximum order quantity</dt><dd>{quantity(a.max_qty)}</dd></div>
          <div><dt>Maximum order value</dt><dd>{money(a.max_notional)}</dd></div><div><dt>Maximum exposure</dt><dd>{money(a.max_exposure)}</dd></div><div><dt>Maximum daily loss</dt><dd>{money(a.max_daily_loss)}</dd></div>
          <div><dt>Daily opening trade limit</dt><dd>{a.max_daily_trades}</dd></div><div><dt>Maximum open positions</dt><dd>{a.max_positions}</dd></div>
          <div><dt>Quantity multiplier</dt><dd>{quantity(a.multiplier)}×</dd></div><div><dt>Quote allocation</dt><dd>{quantity(a.allocation)}%</dd></div></dl>
        <div className="padded actions"><Link className="button button-secondary" to={"/orders?id="+a.id}>Orders</Link><Link className="button button-secondary" to={"/positions?id="+a.id}>Positions</Link><Link className="button button-secondary" to={"/reports?id="+a.id}>Reports</Link></div>
      </Panel>
    </div>
    {!demo&&<SharkConnectionPanel auth={auth} master={master} mode="paper" aal={aal} account={a.id}/>}
    <Modal title="Edit account limits" description="Saved limits are enforced during worker preflight." open={edit} onOpenChange={setEdit}>
      <form className="form-stack" onSubmit={(e:FormEvent<HTMLFormElement>)=>{
        e.preventDefault();
        const f=Object.fromEntries(new FormData(e.currentTarget));
        patch.mutate({id:a.id,patch:{...f,max_daily_trades:Number(f.max_daily_trades),max_positions:Number(f.max_positions)}},
          {onSuccess:()=>setEdit(false)});
      }}>
        <div className="field-grid">{([
          ["max_qty","Max quantity"],["max_notional","Max order value"],["max_exposure","Max exposure"],["max_daily_loss","Daily loss limit"],
          ["max_daily_trades","Daily opening trades"],["max_positions","Open positions"],["multiplier","Quantity multiplier"],["allocation","Allocation %"],
        ] as const).map(([key,label])=><label key={key}>{label}<input required name={key} inputMode="decimal" defaultValue={quantity(String(a[key]))}/></label>)}</div>
        <Failure error={patch.error}/><Button type="submit" variant="primary" disabled={patch.isPending}>Save limits</Button>
      </form>
    </Modal>
  </>;
}

export function Exchange({auth,master,mode,aal}:{auth:Auth;master:boolean;mode:Mode;aal:string}) {
  const capability=useData<{name:string;available:boolean;market:string;types:string[]}[]>("/exchanges",auth);
  const accounts=useData<Account[]>("/accounts",auth);
  return <>
    <PageTitle title="Exchange connections" detail="Verify your Shark account and review your simulated venues."/>
    {master?<SharkConnectionPanel auth={auth} master mode={mode} aal={aal}/>:mode==="paper"&&
      <Panel title="Shark Exchange" detail="Client futures wallets">
        <div className="padded"><Link className="button button-secondary" to="/accounts">Manage my Shark wallet</Link></div>
      </Panel>}
    <Failure error={capability.error || accounts.error}/>
    <div className="exchange-grid">{capability.data?.filter(venue=>venue.available).map((venue)=><Panel key={venue.name} title={venue.name} detail={venue.market} action={<State label="Ready"/>}>
      <div className="padded form-stack">
        <p>{venue.types.join(" / ")} orders · IOC simulator</p>
        <p className="muted">{accounts.data?.filter((a)=>a.venue===venue.name&&a.connected).length??"—"} connected accounts</p>
        <Link className="text-link" to={master?"/risk":"/accounts"}>{master?"Venue risk controls":"Manage my connection"} <ChevronRight size={15}/></Link>
      </div>
    </Panel>)}</div>
  </>;
}

export function Risk({auth}:{auth:Auth}) {
  const d=useData<Summary>("/overview",auth);
  const qc=useQueryClient();
  const [pending,setPending]=useState<{venue:string;stopped:boolean}|null>(null);
  const change=useMutation({
    mutationFn:(patch:{venue:string;stopped:boolean})=>request("/risk/stop",auth,{method:"POST",body:JSON.stringify(patch)}),
    onSuccess:()=>{setPending(null);return qc.invalidateQueries({queryKey:["data",auth.org]});},
  });
  return <>
    <PageTitle title="Risk management" detail="Control new submissions at the workspace, venue, and account levels."/>
    <Failure error={d.error}/>
    <div className="settings-grid">
      <Panel title="Emergency stop" detail="Applies to all new submissions in this workspace." action={<State label={d.data?.stopped?"STOPPED":"Ready"}/>}>
        <div className="padded form-stack"><p className="muted">Already accepted orders remain in reconciliation. Open positions and recorded fills remain visible.</p>
          <div className="settings-row"><div><strong>{money(d.data?.exposure)}</strong><p className="muted">Managed exposure</p></div><Button variant={d.data?.stopped?"primary":"danger"} disabled={!d.data} onClick={()=>d.data&&setPending({venue:"",stopped:!d.data.stopped})}><Power size={17}/>{d.data?.stopped?"Resume trading":"Activate emergency stop"}</Button></div></div>
      </Panel>
      <Panel title="Venue and account stops" detail="Pause a venue or manage limits on the individual account.">
        <div className="padded form-stack">{["Atlas Paper","Meridian Paper"].map((venue)=><div key={venue} className="settings-row"><strong>{venue}</strong>
          <Button disabled={!d.data} onClick={()=>d.data&&setPending({venue,stopped:!d.data.venue_stops[venue]})}>{d.data?.venue_stops[venue]?"Resume venue":"Stop venue"}</Button></div>)}
          <Link className="text-link" to="/accounts">Configure account limits <ChevronRight size={15}/></Link></div>
      </Panel>
    </div>
    <Modal open={!!pending} onOpenChange={(x)=>{if(!x)setPending(null);}} title={pending?.stopped?"Confirm stop":"Confirm resume"}
      description={pending?.venue? `Apply this change to ${pending.venue}.` : "Apply this change to all accounts in the workspace."}>
      <Failure error={change.error}/><div className="modal-actions"><Button onClick={()=>setPending(null)}>Cancel</Button><Button variant={pending?.stopped?"danger":"primary"} disabled={change.isPending} onClick={()=>pending&&change.mutate(pending)}><ShieldAlert size={17}/>{pending?.stopped?"Confirm stop":"Confirm resume"}</Button></div>
    </Modal>
  </>;
}
