import { useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router-dom";
import { Download, ExternalLink, Search } from "lucide-react";
import type { Auth, EventRow, Execution, Fill, Position, Preferences, Summary } from "./api";
import { useData } from "./api";
import { Button, Empty, Failure, PageTitle, Panel, State, Table } from "./components/ui/primitives";
import { csv, latency, money, quantity, timestamp } from "./format";
import { Performance } from "./dashboard";

type BatchTiming = {
  created_at:string; targets:number; submitted:number; first_submitted_at:string|null; last_submitted_at:string|null;
  first_dispatch_ms:number|null; distribution_ms:number|null; needs_review:number; rejected:number;
};

export function Executions({auth,orders=false,master=false}:{auth:Auth;orders?:boolean;master?:boolean}) {
  const [params,setParams]=useSearchParams();
  const batch=params.get("batch")||"";
  const id=batch||params.get("id")||"";
  const state=useLocation().state as {clickMs?:number}|null;
  const timing=useData<BatchTiming>("/executions/batches/"+encodeURIComponent(batch),auth,master&&!orders&&!!batch);
  const [status,setStatus]=useState("");
  const [search,setSearch]=useState("");
  const [offset,setOffset]=useState(0);
  const [side,setSide]=useState("");
  const [day,setDay]=useState("");
  const [tab,setTab]=useState("orders");
  const showFills=orders&&tab==="fills";
  const source=(showFills?"/fills":orders?"/orders":"/executions");
  const data=useData<(Execution|Fill)[]>(source+"?offset="+offset+(id?"&id="+encodeURIComponent(id):""),auth);
  const query=search.toLowerCase().trim();
  const rows=(data.data??[]).filter((r)=>{
    const when=showFills?r.filled_at:"created_at" in r ? r.created_at : r.filled_at;
    const date=when?new Intl.DateTimeFormat("en-CA",{timeZone:"Asia/Kolkata",dateStyle:"short"}).format(new Date(when)):"";
    return (r.name+" "+r.pair+" "+r.venue+" "+r.strategy).toLowerCase().includes(query) &&
      (!status||!("state" in r)||r.state===status) && (!side||r.side===side) && (!day||date===day);
  });
  function exportRows(){
    csv(orders?"northstar-orders.csv":"northstar-executions.csv",["Account","Venue","Pair","Side","Quantity","Filled","Status","Fill price","Timestamp UTC"],rows.map((r)=>[
      r.name,r.venue,r.pair,r.side,r.quantity,"filled_quantity" in r?r.filled_quantity:r.quantity,"state" in r?r.state:"FILL",r.fill_price,r.filled_at,
    ]));
  }
  return <>
    <PageTitle title={orders?"Orders & trades":"Execution monitor"} detail={orders?"Inspect venue submissions and confirmed fill records.":"Track each independent execution from queue to reconciliation."}
      action={<Button onClick={exportRows} disabled={!rows.length}><Download size={17}/>Export CSV</Button>}/>
    {batch&&master&&!orders&&<Panel title="Batch dispatch" detail={`Simulated spot · ${batch.slice(0,8)}`}
      action={<Link className="text-link" to="/latency">Latency profile</Link>}>
      <Failure error={timing.error}/>
      {timing.data&&<div className="padded">
        <dl className="detail-list">
          <div><dt>Created at (UTC)</dt><dd>{new Date(timing.data.created_at).toISOString()}</dd></div>
          <div><dt>Submitted</dt><dd>{timing.data.submitted} / {timing.data.targets} accounts</dd></div>
          {timing.data.first_submitted_at&&<div><dt>First dispatch (UTC)</dt><dd>{new Date(timing.data.first_submitted_at).toISOString()}</dd></div>}
          {timing.data.last_submitted_at&&<div><dt>Latest dispatch (UTC)</dt><dd>{new Date(timing.data.last_submitted_at).toISOString()}</dd></div>}
          {state?.clickMs!=null&&<div><dt>Confirm click to API response</dt><dd>{latency(state.clickMs)}</dd></div>}
          <div><dt>Batch creation to first dispatch</dt><dd>{latency(timing.data.first_dispatch_ms)}</dd></div>
          <div><dt>First to latest dispatch</dt><dd>{latency(timing.data.distribution_ms)}</dd></div>
          <div><dt>Rejected / failed</dt><dd>{timing.data.rejected}</dd></div>
          <div><dt>Unresolved submissions</dt><dd>{timing.data.needs_review}</dd></div>
        </dl>
      </div>}
    </Panel>}
    <Panel title={showFills?"Trade fills":orders?"Order activity":"Account executions"} detail={id?`Filtered by record ${id.slice(0,8)}`:`${rows.length} records on this page`}
      action={id && <Button onClick={()=>{setParams({});setOffset(0);}}>Clear record filter</Button>}>
      <div className="filter-bar">
        {orders&&<div className="segmented small"><Button className={!showFills?"selected":""} onClick={()=>{setTab("orders");setOffset(0);}}>Orders</Button><Button className={showFills?"selected":""} onClick={()=>{setTab("fills");setOffset(0);}}>Fills</Button></div>}
        <label className="search"><Search size={17}/><input aria-label="Search records" placeholder="Client, market or exchange" value={search} onChange={(e)=>setSearch(e.target.value)}/></label>
        {!showFills&&<select aria-label="Execution state" value={status} onChange={(e)=>setStatus(e.target.value)}><option value="">All states</option>{["QUEUED","ACCEPTED","UNKNOWN","PARTIALLY_FILLED","FILLED","REJECTED","CANCELLED","RECONCILIATION_REQUIRED"].map((s)=><option key={s} value={s}>{s.toLowerCase().replaceAll("_"," ")}</option>)}</select>}
        <select aria-label="Order side" value={side} onChange={(e)=>setSide(e.target.value)}><option value="">All sides</option><option>BUY</option><option>SELL</option><option>EXIT</option></select>
        <input type="date" aria-label="Date in Asia/Kolkata" value={day} onChange={(e)=>setDay(e.target.value)}/>
      </div>
      <Failure error={data.error}/>
      {rows.length>0?<Table columns={showFills?["Fill time (IST)","Client","Market","Quantity","Fill price","Fee","Realized P&L"]:
        ["Account","Market / Group","Order","Requested","Submitted","Filled","State","Ack / Fill","Note"]}>
        {rows.map((r)=>"state" in r?<tr key={r.id}><td><Link to={"/accounts/"+r.account_id}>{r.name}</Link><small>{r.venue}</small></td>
          <td>{r.pair}<small>{r.strategy}</small></td><td>{r.side}<small>{r.order_type}</small></td><td>{quantity(r.requested)}</td><td>{quantity(r.submitted_quantity)}</td><td>{quantity(r.filled_quantity)}<small>{r.fill_price?money(r.fill_price):"—"}</small></td>
          <td><State label={r.state}/><small>{timestamp(r.created_at)}</small></td><td>{latency(r.submission_ms)}<small>{latency(r.fill_ms)}</small></td><td className="wrap-cell">{r.reason||"—"}<small>{master&&!orders?<Link to={"/executions?batch="+r.cmd_id}>{r.cmd_id.slice(0,8)}</Link>:r.cmd_id.slice(0,8)}</small></td></tr>:
          <tr key={r.job_id}><td>{timestamp(r.filled_at)}</td><td>{r.name}<small>{r.venue}</small></td><td>{r.pair}<small>{r.side}</small></td>
            <td>{quantity(r.quantity)}</td><td>{money(r.fill_price)}</td><td>{money(r.fee)}</td><td>{money(r.realized,true)}</td></tr>)}
      </Table>:<Empty>{data.isPending?"Loading records…":"No records match this view."}</Empty>}
      {(offset>0||data.data?.length===200)&&<div className="pagination"><Button disabled={offset===0} onClick={()=>setOffset(Math.max(0,offset-200))}>Previous</Button><Button disabled={data.data?.length!==200} onClick={()=>setOffset(offset+200)}>Next page</Button></div>}
    </Panel>
  </>;
}

export function Positions({auth,master}:{auth:Auth;master:boolean}) {
  const [params]=useSearchParams();
  const id=params.get("id");
  const data=useData<Position[]>("/positions"+(id?"?id="+encodeURIComponent(id):""),auth);
  const rows=data.data??[];
  return <>
    <PageTitle title="Open positions" detail="Remaining platform-managed exposure by client, market, and trade group."/>
    <Panel title="Managed positions" detail="Spot positions valued at the simulator reference price">
      <Failure error={data.error}/>
      {rows.length?<Table columns={["Client","Market / Group","Remaining","Avg. entry","Mark price","Cost basis","Unrealized P&L",...(master?["Action"]:[])]}>
        {rows.map((p)=><tr key={p.account_id+p.pair+p.strategy}><td><Link to={"/accounts/"+p.account_id}>{p.name}</Link><small>{p.venue}</small></td>
          <td>{p.pair}<small>{p.strategy}</small></td><td>{quantity(p.quantity)}</td><td>{money(p.average_entry)}</td><td>{money(p.mark_price)}</td><td>{money(p.cost_basis)}</td>
          <td className={Number(p.unrealized)>=0?"positive":"negative"}>{money(p.unrealized,true)}</td>
          {master&&<td><Link className="button button-secondary" to={"/terminal?"+new URLSearchParams({side:"EXIT",pair:p.pair,strategy:p.strategy,account:p.account_id})}>Prepare EXIT <ExternalLink size={14}/></Link></td>}</tr>)}
      </Table>:<Empty>{data.isPending?"Loading positions…":"There are no open managed positions."}</Empty>}
    </Panel>
  </>;
}

const measurementLabels={
  queue:"Queue to worker",
  ack:"Submission to acknowledgement",
  fill:"Submission to first fill",
  exit:"EXIT queued to first fill",
  distribution:"First to last batch dispatch",
};
type Profile={metric:keyof typeof measurementLabels;samples:number;mean:number|null;percentiles:(number|null)[]|null};

export function Analytics({auth}:{auth:Auth}) {
  const data=useData<Profile[]>("/analytics/profile",auth);
  const [rank,setRank]=useState(95);
  return <>
    <PageTitle title="Latency analytics" detail="Simulated execution timings for the last 24 hours." />
    <Panel title="Execution timing" detail="Percentiles use recorded samples. Distribution requires at least two submissions."
      action={<select aria-label="Latency percentile" value={rank} onChange={(e)=>setRank(Number(e.target.value))}>
        {Array.from({length:100},(_,i)=><option key={i} value={i+1}>P{i+1}</option>)}
      </select>}>
      <Failure error={data.error}/>
      {data.data?<Table columns={["Measurement","Samples","Mean","P50","P95","P99",`Selected (P${rank})`]}>
        {Object.entries(measurementLabels).map(([key,label])=>{
          const row=data.data.find((x)=>x.metric===key);
          return row&&<tr key={key}><td>{label}</td><td>{row.samples}</td><td>{latency(row.mean)}</td>
            {[50,95,99,rank].map((n,i)=><td key={i}>{latency(row.percentiles?.[n-1])}</td>)}</tr>;
        })}
      </Table>:<Empty>{data.isPending?"Loading latency measurements…":"Latency measurements are unavailable."}</Empty>}
    </Panel>
  </>;
}

type FillBreakdown={
  dimension:"total"|"client"|"market"|"hour"; name:string|null; account_id:string|null; pair:string|null; hour:string|null;
  fills:number; gains:string; losses:string; realized:string; fees:string;
};

function RangeReport({auth,account}:{auth:Auth;account:string|null}) {
  const [windowRange,setWindowRange]=useState(()=>{
    const now=new Date();
    const start=new Date(Date.UTC(now.getUTCFullYear(),now.getUTCMonth(),now.getUTCDate()));
    return {from:start.toISOString().slice(0,16),to:new Date(start.getTime()+86400000).toISOString().slice(0,16)};
  });
  const [error,setError]=useState<Error|null>(null);
  const [dimension,setDimension]=useState<"client"|"market"|"hour">(account?"market":"client");
  const query=new URLSearchParams({from:windowRange.from+":00Z",to:windowRange.to+":00Z"});
  if(account) query.set("id",account);
  const report=useData<FillBreakdown[]>("/reports/range?"+query,auth);
  const total=report.data?.find((row)=>row.dimension==="total");
  const rows=report.data?.filter((row)=>row.dimension===dimension)??[];
  const label=(row:FillBreakdown)=>row.name??row.pair??(row.hour?timestamp(row.hour,"UTC"):"Consolidated");
  function exportRange(){
    csv("northstar-range-report.csv",["From UTC (inclusive)","To UTC (exclusive)","Group","Account ID","Client","Market","Hour UTC","Fills","Gains USDT","Losses USDT","Realized USDT","Fees USDT"],
      (report.data??[]).map((row)=>[query.get("from"),query.get("to"),row.dimension,row.account_id,row.name,row.pair,row.hour,row.fills,row.gains,row.losses,row.realized,row.fees]));
  }
  return <Panel title="Time-range report" detail="Simulated fills · UTC · USDT" action={
    <Button onClick={exportRange} disabled={!total?.fills}><Download size={16}/>Range CSV</Button>
  }>
    <form className="filter-bar" onSubmit={(event)=>{
      event.preventDefault();
      const values=new FormData(event.currentTarget);
      const from=String(values.get("from"));
      const to=String(values.get("to"));
      const duration=Date.parse(to+"Z")-Date.parse(from+"Z");
      if(!Number.isFinite(duration)||duration<=0||duration>31*86400000) {
        setError(new Error("Choose a UTC range of up to 31 days, with the end after the start."));
        return;
      }
      setError(null);
      setWindowRange({from,to});
    }}>
      <label>From (UTC)<input type="datetime-local" required name="from" defaultValue={windowRange.from}/></label>
      <label>To (UTC, exclusive)<input type="datetime-local" required name="to" defaultValue={windowRange.to}/></label>
      <Button type="submit">Apply range</Button>
      <label>Group by<select value={dimension} onChange={(event)=>setDimension(event.target.value as typeof dimension)}>
        <option value="client">Client</option><option value="market">Market</option><option value="hour">Hour (UTC)</option>
      </select></label>
    </form>
    <Failure error={error||report.error}/>
    {total?.fills?<Table columns={[dimension==="hour"?"Hour (UTC)":dimension==="client"?"Client":"Market","Fills","Gains","Losses","Realized P&L","Fees"]}>
      {[total,...rows].map((row)=><tr key={row.account_id??row.pair??row.hour??"total"}>
        <td>{row.account_id?<Link to={"/accounts/"+row.account_id}>{label(row)}</Link>:label(row)}</td>
        <td>{row.fills}</td><td>{quantity(row.gains)}</td><td>{quantity(row.losses)}</td><td>{quantity(row.realized)}</td><td>{quantity(row.fees)}</td>
      </tr>)}
    </Table>:<Empty>{report.isPending?"Loading range report…":"No fills in this range."}</Empty>}
    <p className="padded muted">Realized P&L includes allocated entry and exit fees. The fees column shows fees charged on fills within the selected range.</p>
  </Panel>;
}

export function Reports({auth,pnl=false,master=false}:{auth:Auth;pnl?:boolean;master?:boolean}) {
  const [params]=useSearchParams();
  const id=params.get("id");
  const [period,setPeriod]=useState("daily");
  const [group,setGroup]=useState("name");
  const [offset,setOffset]=useState(0);
  const summary=useData<Summary>("/pnl",auth);
  const archive=useData<{report_day:string;fills:number;realized:string;fees:string}[]>("/reports/daily",auth,master&&!pnl&&!id);
  const fills=useData<Fill[]>("/reports?offset="+offset+(id?"&id="+encodeURIComponent(id):""),auth);
  const d=summary.data;
  const rows=fills.data??[];
  const counts=Map.groupBy(rows,(row)=>group==="venue"?row.venue:group==="pair"?row.pair:row.name);
  const zone=d?.report_timezone||"Asia/Kolkata";
  const print=()=>window.print();
  function download(){
    csv("northstar-fills.csv",["Date UTC","Account","Venue","Pair","Side","Quantity","Fill price","Fee USDT","Realized USDT"],
      rows.map((r)=>[r.filled_at,r.name,r.venue,r.pair,r.side,r.quantity,r.fill_price,r.fee,r.realized]));
  }
  return <>
    <PageTitle title={pnl?"Profit & loss":"Reports"} detail="Review fill-backed performance and export the current report." action={<div className="actions"><Button onClick={download} disabled={!rows.length}><Download size={16}/>CSV</Button><Button onClick={print}>Print / save PDF</Button></div>}/>
    <Failure error={summary.error || fills.error}/>
    {!pnl&&<RangeReport key={id??"workspace"} auth={auth} account={id}/>}
    {d&&!id&&<div className="metrics report-metrics">{[["Realized P&L",money(d.realized,true)],["Unrealized P&L",money(d.unrealized,true)],["Trading fees",money(d.fees)],["Executed fills",String(d.fills)]].map(([label,value])=>
      <div className="metric" key={label}><span className="muted">{label}</span><strong>{value}</strong></div>)}</div>}
    {pnl&&d&&!id&&<Panel title="Daily realized P&L" detail={zone+" · USDT"}>{d.series.length?<Performance summary={d}/>:<Empty>No recorded fills to chart.</Empty>}</Panel>}
    {!id&&<Panel title="Trading summary" detail={`Most recent 30 days · ${zone}`} action={<select aria-label="Report period" value={period} onChange={(e)=>setPeriod(e.target.value)}><option value="daily">Daily</option><option value="monthly">Monthly</option></select>}>
      {d?.series.length ? <Table columns={["Period","Fills","Realized P&L","Fees"]}>
        {period==="daily"?d.series.slice().reverse().map((r)=><tr key={r.day}><td>{r.day}</td><td>{r.fills}</td><td>{money(r.realized,true)}</td><td>{money(r.fees)}</td></tr>):
          d.months.slice().reverse().map((r)=><tr key={r.month}><td>{r.month}</td><td>{r.fills}</td><td>{money(r.realized,true)}</td><td>{money(r.fees)}</td></tr>)}
      </Table>:<Empty>Trading summaries appear after the first fill.</Empty>}
    </Panel>}
    {master&&!pnl&&!id&&<Panel title="Scheduled reports" detail="Workspace snapshots generated daily in Asia/Kolkata">
      <Failure error={archive.error}/>
      {archive.data?.length?<Table columns={["Report date","Fills","Realized P&L","Fees"]}>
        {archive.data.map((row)=><tr key={row.report_day}><td>{row.report_day}</td><td>{row.fills}</td><td>{money(row.realized,true)}</td><td>{money(row.fees)}</td></tr>)}
      </Table>:<Empty>No scheduled reports yet.</Empty>}
    </Panel>}
    <Panel title="Fill ledger" detail="Grouped by the selected dimension for this page." action={<select aria-label="Group fills" value={group} onChange={(e)=>setGroup(e.target.value)}><option value="name">By client</option><option value="venue">By exchange</option><option value="pair">By market</option></select>}>
      {rows.length?[...counts].map(([key,items])=><section key={key} className="report-group"><h3>{key}</h3><Table columns={[`Date (${zone})`,"Account","Pair","Side","Quantity","Price","Fee","Realized"]}>{items.map((r)=>
        <tr key={r.job_id}><td>{timestamp(r.filled_at,zone)}</td><td>{r.name}</td><td>{r.pair}</td><td>{r.side}</td><td>{quantity(r.quantity)}</td><td>{money(r.fill_price)}</td><td>{money(r.fee)}</td><td>{money(r.realized,true)}</td></tr>)}</Table></section>):<Empty>{fills.isPending?"Loading fills…":"No fills to export."}</Empty>}
      {(offset>0||rows.length===200)&&<div className="pagination"><Button disabled={offset===0} onClick={()=>setOffset(Math.max(0,offset-200))}>Previous</Button><Button disabled={rows.length!==200} onClick={()=>setOffset(offset+200)}>Next page</Button></div>}
    </Panel>
  </>;
}

export function Events({auth,audit=false,master=false}:{auth:Auth;audit?:boolean;master?:boolean}) {
  const [offset,setOffset]=useState(0);
  const data=useData<EventRow[]>((audit?"/audit":"/notifications")+"?offset="+offset,auth);
  const rows=data.data??[];
  const settings=useData<Preferences>("/settings",auth,!audit);
  const deliveries=useData<{report_day:string;channel:string;status:string;updated_at:string}[]>("/notifications/deliveries",auth,master&&!audit);
  return <>
    <PageTitle title={audit?"Audit log":"Notifications"} detail={audit?"Recorded workspace actions and execution transitions.":"In-app updates from executed trades and risk controls."}/>
    <Panel title={audit?"Workspace event history":"In-app activity"} detail="Timestamps shown in Asia/Kolkata">
      <Failure error={data.error}/>
      {rows.length?<Table columns={["Time (IST)","Event","Account","Details"]}>{rows.map((x)=><tr key={x.id}>
        <td>{timestamp(x.ts)}</td><td>{x.kind.replaceAll("."," ").replaceAll("_"," ").toLowerCase()}</td><td>{x.name??x.account_id?.slice(-8)??"Workspace"}</td>
        <td className="wrap-cell">{x.details.reason || (x.details.stopped!==undefined ? (x.details.stopped?"Stopped":"Resumed")+" · "+(x.details.venue||"Workspace") : x.details.job_id?.slice(0,8) || (audit?JSON.stringify(x.details):"—"))}</td>
      </tr>)}</Table>:<Empty>{data.isPending?"Loading events…":settings.data?.in_app===false?"In-app notifications are paused in Settings.":"No events to show."}</Empty>}
      {(offset>0||rows.length===200)&&<div className="pagination"><Button disabled={offset===0} onClick={()=>setOffset(Math.max(0,offset-200))}>Previous</Button><Button disabled={rows.length!==200} onClick={()=>setOffset(offset+200)}>Next page</Button></div>}
    </Panel>
    {master&&!audit&&deliveries.data&&deliveries.data.length>0&&<Panel title="Outbound report status" detail="Accepted means the provider acknowledged the request.">
      <Table columns={["Report date","Channel","Provider status","Updated (IST)"]}>
        {deliveries.data.map((row)=><tr key={row.report_day+row.channel}><td>{row.report_day}</td><td>{row.channel}</td><td><State label={row.status}/></td><td>{timestamp(row.updated_at)}</td></tr>)}
      </Table>
    </Panel>}
  </>;
}
