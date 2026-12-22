import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { ArrowRight, Crosshair, ShieldCheck } from "lucide-react";
import { z } from "zod";
import type { Account, Auth, Preview, Summary } from "./api";
import { request, useData } from "./api";
import { Button, Empty, Failure, Modal, PageTitle, Panel, State, Table } from "./components/ui/primitives";
import { money, quantity } from "./format";

const instruction = z.object({
  side:z.enum(["BUY","SELL","EXIT"]),
  pair:z.enum(["BTC/USDT","ETH/USDT","SOL/USDT"]),
  strategy:z.string().regex(/^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$/,"Use up to 40 letters, numbers, underscores or hyphens."),
  order_type:z.enum(["MARKET","LIMIT"]),
  sizing:z.enum(["fixed","multiplier","allocation"]),
  accounts:z.array(z.string()).min(1,"Select at least one account.").max(100,"Select up to 100 accounts per instruction."),
  quantity:z.string(),
  limit_price:z.string(),
}).superRefine((x,ctx)=>{
  if (x.side!=="EXIT" && x.sizing!=="allocation" && (!/^\d+(\.\d{1,6})?$/.test(x.quantity) || Number(x.quantity)<=0)) ctx.addIssue({code:"custom",path:["quantity"],message:"Enter a positive quantity with at most six decimals."});
  if (x.order_type==="LIMIT" && (!/^\d+(\.\d{1,2})?$/.test(x.limit_price) || Number(x.limit_price)<=0)) ctx.addIssue({code:"custom",path:["limit_price"],message:"Enter a positive limit price with at most two decimals."});
});
type Instruction=z.infer<typeof instruction>;
type Ticket={ command:Instruction; rows:Preview[]; key:string };

function UTCClock() {
  const [now,setNow]=useState(()=>new Date());
  useEffect(()=>{
    const timer=window.setInterval(()=>setNow(new Date()),1000);
    return ()=>window.clearInterval(timer);
  },[]);
  return <time className="mode" dateTime={now.toISOString()}>{now.toISOString().slice(11,19)} UTC</time>;
}

export function Terminal({auth,aal}:{auth:Auth;aal:string}) {
  const [params]=useSearchParams();
  const initialSide=params.get("side")==="EXIT"?"EXIT":"BUY";
  const initialPair=params.get("pair");
  const defaults:Instruction={ side:initialSide,pair:initialPair==="ETH/USDT"||initialPair==="SOL/USDT"?initialPair:"BTC/USDT",strategy:params.get("strategy")||"core",
    order_type:"MARKET",sizing:"fixed",quantity:"0.01",limit_price:"",accounts:params.get("account")?[params.get("account")!]:[] };
  const form=useForm<Instruction>({ defaultValues:defaults,resolver:zodResolver(instruction) });
  const values=form.watch();
  const accounts=useData<Account[]>("/accounts",auth);
  const markets=useData<Record<string,string>>("/trading/markets",auth);
  const summary=useData<Summary>("/overview",auth);
  const qc=useQueryClient();
  const navigate=useNavigate();
  const [ticket,setTicket]=useState<Ticket|null>(null);
  const [confirm,setConfirm]=useState(false);
  const preview=useMutation({ mutationFn:(command:Instruction)=>request<Preview[]>("/trading/preview",auth,{ method:"POST",body:JSON.stringify(command) }),
    onSuccess:(rows,command)=>setTicket({rows,command,key:crypto.randomUUID()}) });
  const submit=useMutation({
    mutationFn:async ({ticket,clickedAt}:{ticket:Ticket;clickedAt:number})=>{
      const result=await request<{id:string}>("/trading/commands",auth,{
        method:"POST",headers:{"Idempotency-Key":ticket.key},
        body:JSON.stringify({command:ticket.command,preview:ticket.rows}),
      });
      return {...result,clickMs:performance.now()-clickedAt};
    },
    onSuccess:({id,clickMs})=>{
      void qc.invalidateQueries({queryKey:["data",auth.org]});
      navigate("/executions?batch="+id,{state:{clickMs}});
    },
  });
  const validated = instruction.safeParse(values);
  const stale = !!ticket && (!validated.success || JSON.stringify(validated.data)!==JSON.stringify(ticket.command));
  const eligible=ticket?.rows.filter((row)=>!row.reason).length??0;
  const targets=accounts.data??[];
  const ready=targets.filter((x)=>x.connected&&x.authorized&&x.enabled&&
    !summary.data?.venue_stops[x.venue]&&x[values.side==="BUY"?"copy_buy":values.side==="SELL"?"copy_sell":"copy_exit"]);
  const readyIDs=new Set(ready.map((x)=>x.id));
  function pick(id:string) { form.setValue("accounts",values.accounts.includes(id)?values.accounts.filter((x)=>x!==id):[...values.accounts,id]); }
  return <>
    <PageTitle title="Trading terminal" detail="Set an instruction, review each client quantity, then queue the eligible orders." action={<div className="actions"><span className="mode"><i/>Simulated spot</span><UTCClock/></div>}/>
    <nav className="actions" aria-label="Master trader workflow">
      <Link className="button button-secondary" to="/exchanges">Exchange connections</Link>
      <Link className="button button-secondary" to="/accounts">Client accounts</Link>
      <Link className="button button-secondary" to="/positions">Open positions</Link>
      <Link className="button button-secondary" to="/executions">Execution monitor</Link>
      <Link className="button button-secondary" to="/reports">Reports</Link>
    </nav>
    {aal!=="aal2"&&<p className="muted">Complete <Link className="text-link" to="/settings">MFA in Settings</Link> to submit a batch.</p>}
    <Failure error={accounts.error || markets.error || summary.error}/>
    {summary.data?.stopped && <div className="failure">Emergency stop is active. Resume in Risk management to submit new orders.</div>}
    <form onSubmit={form.handleSubmit((v)=>preview.mutate(v))} className="terminal-grid">
      <Panel title="Order ticket" detail="One instruction fans out to the selected accounts.">
        <div className="padded form-stack">
          <div className="segmented">{(["BUY","SELL","EXIT"] as const).map((side)=><Button key={side} className={values.side===side?"selected":""} aria-pressed={values.side===side} onClick={()=>{form.setValue("side",side);if(side!=="BUY"&&values.sizing==="allocation")form.setValue("sizing","fixed");}}>{side}</Button>)}</div>
          <div className="field-grid">
            <label>Market<select {...form.register("pair")}><option>BTC/USDT</option><option>ETH/USDT</option><option>SOL/USDT</option></select></label>
            <label>Order type<select {...form.register("order_type")}><option value="MARKET">Market</option><option value="LIMIT">Limit (IOC)</option></select></label>
            <label>Trade group<input {...form.register("strategy")} maxLength={40}/><small>{form.formState.errors.strategy?.message}</small></label>
            {values.side!=="EXIT" && <label>Sizing policy<select {...form.register("sizing")}><option value="fixed">Fixed quantity</option><option value="multiplier">Client multiplier</option>{values.side==="BUY" && <option value="allocation">Client allocation</option>}</select></label>}
            {values.side!=="EXIT" && values.sizing!=="allocation" && <label>Quantity ({values.pair.split("/")[0]})<input inputMode="decimal" {...form.register("quantity")} /><small>{form.formState.errors.quantity?.message}</small></label>}
            {values.order_type==="LIMIT" && <label>Limit price (USDT)<input inputMode="decimal" {...form.register("limit_price")} /><small>{form.formState.errors.limit_price?.message}</small></label>}
          </div>
          {values.side==="EXIT" && <p className="muted">EXIT uses the remaining spot quantity in this market and trade group on each selected account.</p>}
          <div className="reference"><Crosshair size={16}/><span>Simulation reference</span><strong>{money(markets.data?.[values.pair])}</strong></div>
        </div>
      </Panel>
      <Panel title="Target accounts" detail={`${values.accounts.length} selected · ${ready.length} available for preflight`}
        action={<div className="actions"><Button disabled={!ready.length} onClick={()=>form.setValue("accounts",ready.slice(0,100).map((account)=>account.id))}>{ready.length>100?"Select first 100 ready":"Select ready"}</Button>
          <Button disabled={!values.accounts.length} onClick={()=>form.setValue("accounts",[])}>Clear</Button></div>}>
        <div className="check-list">{targets.map((x)=><label key={x.id}>
          <input type="checkbox" checked={values.accounts.includes(x.id)} disabled={values.accounts.length>=100&&!values.accounts.includes(x.id)} onChange={()=>pick(x.id)}/>
          <span>{x.name}<small>{x.venue} · {money(x.balance)} available</small></span>
          <State label={readyIDs.has(x.id)?"Ready for preflight":!x.connected?"Disconnected":!x.authorized?"Consent required":!x.enabled?"Paused":summary.data?.venue_stops[x.venue]?"Venue stopped":values.side+" disabled"}/>
        </label>)}</div>
        {!targets.length && <Empty>No target accounts available.</Empty>}
        {form.formState.errors.accounts && <div className="padded failure">{form.formState.errors.accounts.message}</div>}
      </Panel>
      <div className="ticket-actions"><Failure error={preview.error}/><div className="actions"><Button onClick={()=>{form.reset(defaults);setTicket(null);preview.reset();}}>Clear</Button>
        <Button type="submit" variant="primary" disabled={preview.isPending}>{preview.isPending?"Checking…":"Preview instruction"} <ArrowRight size={16}/></Button></div></div>
    </form>
    {ticket && <Panel title="Account preflight" detail={`${eligible} eligible · ${ticket.rows.length-eligible} blocked · ${ticket.command.pair} · ${ticket.command.side}`}
      action={<Button variant="primary" onClick={()=>setConfirm(true)} disabled={!eligible || stale || summary.data?.stopped || aal!=="aal2"}><ShieldCheck size={17}/>Review &amp; confirm</Button>}>
      {stale && <p className="padded muted">The ticket changed. Preview again before submitting.</p>}
      <Table columns={["Account","Exchange","Final quantity","Estimated USDT","Validation"]}>{ticket.rows.map((row)=><tr key={row.id}><td>{row.name}</td><td>{row.venue}</td><td>{quantity(row.quantity)}</td><td>{money(row.estimated)}</td><td><State label={row.reason||"Ready"} tone={row.reason?"bad":"good"}/></td></tr>)}</Table>
    </Panel>}
    <Modal open={confirm} onOpenChange={setConfirm} title="Confirm instruction" description={ticket ? `${ticket.command.side} · ${ticket.command.pair} · ${eligible} eligible accounts. The worker validates each account again before submission.` : ""}>
      <Failure error={submit.error}/><div className="modal-actions"><Button onClick={()=>setConfirm(false)}>Go back</Button><Button variant="primary" disabled={!ticket || stale || submit.isPending || aal!=="aal2" || summary.data?.stopped} onClick={()=>ticket&&submit.mutate({ticket,clickedAt:performance.now()})}>{submit.isPending?"Queuing…":"Queue simulated orders"}</Button></div>
    </Modal>
  </>;
}
