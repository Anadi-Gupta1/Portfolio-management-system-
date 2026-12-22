import { Link } from "react-router-dom";
import { Activity, ArrowDownRight, ArrowRight, ArrowUpRight, ChartNoAxesCombined, CircleCheck, Radio, ShieldAlert, Users, Wallet } from "lucide-react";
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { Account, Auth, Execution, Summary } from "./api";
import { useData } from "./api";
import { Empty, Failure, PageTitle, Panel, State, Table } from "./components/ui/primitives";
import { latency, money, quantity, timestamp } from "./format";

export function Dashboard({auth,master,online}:{auth:Auth;master:boolean;online:boolean}) {
  const summary=useData<Summary>("/overview",auth);
  const executions=useData<Execution[]>("/executions",auth);
  const accounts=useData<Account[]>("/accounts",auth);
  const d=summary.data;
  return <>
    <PageTitle title="Operations overview" detail="Track account connectivity, order outcomes, and managed exposure."
      action={master && <Link className="button button-primary" to="/terminal">New instruction <ArrowUpRight size={17}/></Link>}/>
    {d?.stopped && <div className="failure stop-banner"><ShieldAlert size={18}/> Emergency stop active <Link to="/risk">Review risk controls</Link></div>}
    <Failure error={summary.error}/>
    <div className="metrics">
      <Metric icon={<Users size={18}/>} label="Active accounts" value={d ? String(d.active).padStart(2,"0") : "—"} sub={d ? `${d.connected} connected of ${d.total} total` : "Accounts available to trade"}/>
      <Metric icon={<Activity size={18}/>} label="Fills today" value={d ? String(d.fills_today).padStart(2,"0") : "—"} sub={d ? `${d.pending} executions in progress` : "Reporting day"}/>
      <Metric icon={<ChartNoAxesCombined size={18}/>} label="Realized P&L" value={money(d?.realized,true)} sub={`${money(d?.fees)} total fees`} tone={Number(d?.realized)>=0?"positive":"negative"}/>
      <Metric icon={<Wallet size={18}/>} label="Managed exposure" value={money(d?.exposure)} sub={d ? `${d.positions} open positions` : "Open position value"}/>
    </div>
    <div className="dashboard-middle">
      <Panel title="Trading performance" detail="Daily realized P&L · USDT" action={<Link className="text-link" to="/pnl">View P&L <ArrowRight size={15}/></Link>} className="chart-panel">
        {d && d.series.length > 0 ? <Performance summary={d}/> : <div className="chart-empty"><ChartNoAxesCombined size={25}/><p>Daily performance appears after the first fill.</p></div>}
      </Panel>
      <Panel title="Execution health" detail="Settlement and exchange responses" className="health-panel">
        <div className="health-content">
          <div className="stream-line"><div className={`stream-dot ${online?"stream-online":""}`}><Radio size={19}/></div><div><strong>{online?"Live updates connected":"Reconnecting stream"}</strong><small>{online?"Receiving workspace events":"REST refresh is active"}</small></div><State label={online?"Ready":"Polling"} /></div>
          <dl><div><dt>Filled executions</dt><dd>{d?.successful??"—"}</dd></div><div><dt>Partially filled</dt><dd>{d?.partial??"—"}</dd></div><div><dt>Failed or rejected</dt><dd className={d?.failed?"negative":""}>{d?.failed??"—"}</dd></div>
            <div><dt>Mean acknowledgement</dt><dd>{latency(d?.submission_ms)}</dd></div><div><dt>Mean first fill</dt><dd>{latency(d?.fill_ms)}</dd></div></dl>
        </div>
      </Panel>
    </div>
    <div className="dashboard-bottom">
      <Panel title="Recent executions" detail="Latest account-level instructions" action={<Link className="text-link" to="/executions">View monitor <ArrowRight size={15}/></Link>}>
        <Failure error={executions.error}/>
        {executions.data?.length ? <Table columns={["Account","Market","Filled","Status","Time (IST)"]}>{executions.data.slice(0,6).map((x)=><tr key={x.id}>
          <td><Link to={`/executions?id=${x.id}`}>{x.name}</Link><small>{x.venue}</small></td>
          <td>{x.pair}<small className={x.side==="BUY"?"positive":"muted"}>{x.side}</small></td><td>{quantity(x.filled_quantity)}</td><td><State label={x.state}/></td><td>{timestamp(x.created_at)}</td></tr>)}</Table>
          : <Empty>{executions.isPending?"Loading executions…":"No account executions yet."}</Empty>}
      </Panel>
      <Panel title="Account connectivity" detail="Trading participation by client" action={<Link className="text-link" to="/accounts">Accounts <ArrowRight size={15}/></Link>}>
        <Failure error={accounts.error}/>
        <ul className="client-list">{accounts.data?.slice(0,5).map((x)=><li key={x.id}><Link to={"/accounts/"+x.id}><span className="client-avatar">{x.name.split(" ").map((part)=>part.charAt(0)).slice(0,2).join("")}</span><span>{x.name}<small>{x.venue}</small></span></Link>
          {x.connected && x.enabled && x.authorized ? <CircleCheck size={17} className="positive"/> : <State label={!x.connected?"Disconnected":!x.authorized?"Consent required":"Paused"}/>}</li>)}</ul>
        {!accounts.isPending && !accounts.data?.length && <Empty>No accounts available.</Empty>}
      </Panel>
    </div>
  </>;
}

function Metric({label,value,sub,icon,tone=""}:{label:string;value:string;sub:string;icon:React.ReactNode;tone?:string}) {
  return <section className="metric"><div className="metric-label"><span>{label}</span><span className="metric-icon">{icon}</span></div>
    <strong className={tone}>{value}</strong><div className="metric-sub">
      {tone === "positive" ? <ArrowUpRight size={14}/> : tone === "negative" ? <ArrowDownRight size={14}/> : null}{sub}</div></section>;
}

export function Performance({summary}:{summary:Summary}) {
  const chart=summary.series.map((day)=>({label:new Intl.DateTimeFormat("en-IN",{day:"numeric",month:"short",timeZone:"UTC"}).format(new Date(day.day)),realized:Number(day.realized)}));
  return <div className="chart"><ResponsiveContainer width="100%" height="100%">
    <AreaChart data={chart} margin={{top:18,right:18,left:-10,bottom:6}}>
      <defs><linearGradient id="pnl-fill" x1="0" y1="0" x2="0" y2="1"><stop offset="0%" stopColor="var(--accent)" stopOpacity={0.24}/><stop offset="100%" stopColor="var(--accent)" stopOpacity={0}/></linearGradient></defs>
      <CartesianGrid vertical={false} stroke="var(--line)" strokeDasharray="3 5" />
      <XAxis dataKey="label" tick={{fill:"var(--muted)",fontSize:11}} tickLine={false} axisLine={false} minTickGap={25}/>
      <YAxis tickFormatter={(n:number)=>`$${n}`} tick={{fill:"var(--muted)",fontSize:11}} tickLine={false} axisLine={false}/>
      <Tooltip formatter={(x)=>[money(Number(x),true),"Realized P&L"]} contentStyle={{background:"var(--panel)",border:"1px solid var(--line)",borderRadius:8}} labelStyle={{color:"var(--text)"}} itemStyle={{color:"var(--text)"}}/>
      <Area type="monotone" dataKey="realized" stroke="var(--accent)" strokeWidth={2.5} fill="url(#pnl-fill)" isAnimationActive={false} dot={chart.length===1}/>
    </AreaChart>
  </ResponsiveContainer></div>;
}
