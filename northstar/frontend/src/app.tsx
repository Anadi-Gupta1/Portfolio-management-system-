import { useEffect, useState } from "react";
import { Link, NavLink, Navigate, Route, Routes, useLocation } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Activity, Bell, BookOpen, ChartNoAxesCombined, ChevronDown, ChevronsUpDown, CircleHelp, Command, FileBarChart2, Gauge, LayoutDashboard, Menu, Moon, Orbit, PlugZap, Settings2, Shield, SquareTerminal, Sun, Users, Wallet, X } from "lucide-react";
import { request, streamURL, supabase, useData } from "./api";
import type { Auth, Member, Mode } from "./api";
import { Button, Empty, Failure } from "./components/ui/primitives";
import { Mfa, ResetPassword, SignIn, useSession } from "./auth";
import { Dashboard } from "./dashboard";
import { SharkLive } from "./shark-live";
import { ReportingSettings } from "./settings";
import { Terminal } from "./terminal";
import { Accounts, Exchange, Risk } from "./accounts";
import { Analytics, Events, Executions, Positions, Reports } from "./records";

const operations = [
  { label:"Overview", path:"/", icon:LayoutDashboard },
  { label:"Trading terminal", path:"/terminal", icon:SquareTerminal, master:true },
  { label:"Shark live trading", path:"/shark-live", icon:Shield, master:true },
  { label:"Client accounts", path:"/accounts", icon:Users },
  { label:"Exchange connections", path:"/exchanges", icon:PlugZap },
  { label:"Execution monitor", path:"/executions", icon:Activity },
  { label:"Orders & trades", path:"/orders", icon:BookOpen },
  { label:"Open positions", path:"/positions", icon:Wallet },
];
const intelligence = [
  { label:"Risk management", path:"/risk", icon:Shield, master:true },
  { label:"Latency analytics", path:"/latency", icon:Gauge },
  { label:"Profit & loss", path:"/pnl", icon:ChartNoAxesCombined },
  { label:"Reports", path:"/reports", icon:FileBarChart2 },
];
const workspace = [
  { label:"Notifications", path:"/notifications", icon:Bell },
  { label:"Audit log", path:"/audit", icon:Command, master:true },
  { label:"Settings", path:"/settings", icon:Settings2 },
];

function useStream(auth: Auth) {
  const qc = useQueryClient();
  const [online,setOnline] = useState(false);
  useEffect(() => {
    let stopped = false, timer: ReturnType<typeof setTimeout>, connection: WebSocket | null = null, retry = 0;
    setOnline(false);
    function connect() {
      if (stopped) return;
      const socket = new WebSocket(streamURL());
      connection = socket;
      socket.onopen = () => socket.send(JSON.stringify({ token:auth.token, org_id:auth.org }));
      socket.onmessage = () => {
        retry = 0;
        setOnline(true);
        void qc.invalidateQueries({ queryKey:["data",auth.org] });
      };
      socket.onclose = () => {
        if (stopped) return;
        setOnline(false);
        timer = setTimeout(connect,Math.min(15000,1000 * 2 ** retry++));
      };
      socket.onerror = () => socket.close();
    }
    connect();
    return () => { stopped = true; clearTimeout(timer); connection?.close(); };
  }, [auth.org,auth.token,qc]);
  return online;
}

export function App() {
  const cfg = useQuery({ queryKey:["config"], queryFn:()=>request<{mode:Mode}>("/config") });
  const session = useSession();
  const [persona,setPersona] = useState("demo-master");
  const [org,setOrg] = useState<string>();
  const [theme,setTheme] = useState(() => localStorage.getItem("northstar-theme") === "light" ? "light" : "dark");
  const qc = useQueryClient();
  const location = useLocation();
  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("northstar-theme",theme);
  }, [theme]);
  const token = cfg.data?.mode === "demo" ? persona : session?.access_token;
  const me = useQuery({
    queryKey:["membership",token,org],
    enabled:!!token, queryFn:()=>request<Member>("/auth/me",{ token:token!,org }),
  });
  // Drop cached tenant data before entering a different session or persona.
  function changeIdentity(next?: string, area?: string) {
    qc.removeQueries({queryKey:["data"]});
    if (next) setPersona(next);
    setOrg(area);
  }
  if (location.pathname === "/reset") return <ResetPassword />;
  if (cfg.isPending) return <Empty>Connecting to Northstar…</Empty>;
  if (cfg.isError) return <div className="auth-page"><div className="auth-card"><h1>Workspace unavailable</h1><Failure error={cfg.error} /><Button onClick={()=>void cfg.refetch()}>Retry</Button></div></div>;
  if (!token) return <SignIn />;
  if (me.isPending) return <Empty>Opening workspace…</Empty>;
  if (!me.data || me.isError) return <div className="auth-page"><div className="auth-card"><h1>Workspace access</h1>
    <Failure error={me.error}/><Button onClick={()=>void me.refetch()}>Retry</Button>
    {cfg.data?.mode === "paper" && <Button onClick={()=>void supabase?.auth.signOut()}>Sign out</Button>}</div></div>;
  const member=me.data;
  return <Workspace key={member.active.org_id + member.active.user_id} auth={{ token,org:member.active.org_id }} member={member}
    theme={theme} toggleTheme={()=>setTheme(theme==="light"?"dark":"light")} selectOrg={(id)=>changeIdentity(undefined,id)}
    demoSwitch={()=>changeIdentity(persona==="demo-master"?"demo-client":"demo-master")}
    signOut={async()=>{await supabase?.auth.signOut();changeIdentity();}} />;
}

function Workspace({ auth,member,theme,toggleTheme,selectOrg,demoSwitch,signOut }: {
  auth:Auth;member:Member;theme:string;toggleTheme:()=>void;selectOrg:(id:string)=>void;demoSwitch:()=>void;signOut:()=>Promise<void>;
}) {
  const [collapsed,setCollapsed] = useState(false);
  const [open,setOpen] = useState(false);
  const online=useStream(auth);
  const { role,mode }=member.active;
  const master=role==="master";
  const admin=role==="admin";
  const loc=useLocation();
  const health=useData<{status:string}>("/health",auth,admin);
  const name = master ? "Master trader" : admin ? "Administrator" : "Client portal";
  const groups = [{title:"Workspace",nodes:operations},{title:"Intelligence",nodes:intelligence},{title:"System",nodes:workspace}];
  const current = groups.flatMap((group)=>group.nodes).find((link)=>link.path==="/" ? loc.pathname==="/" : loc.pathname.startsWith(link.path))?.label || "Workspace";
  return <div className={`shell ${collapsed ? "collapsed" : ""}`}>
    <a className="skip" href="#work">Skip to content</a>
    {open && <button type="button" className="scrim" aria-label="Close navigation" onClick={()=>setOpen(false)}/>}
    <aside className={`sidebar ${open?"sidebar-open":""}`}>
      <Link to="/" className="brand" onClick={()=>setOpen(false)}><span className="brand-mark"><Orbit size={23} /></span><span className="brand-word">Northstar<small>Trading operations</small></span></Link>
      <button type="button" className="org" onClick={()=>setCollapsed(!collapsed)} aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}><span className="org-icon">N</span><span className="org-label">{member.active.organization}<small>{name}</small></span><ChevronsUpDown size={15}/></button>
      <nav aria-label="Main navigation">
        {groups.map(({title,nodes})=><div className="nav-group" key={title}><span className="nav-label">{title}</span>
          {nodes.filter((node)=>(mode!=="demo"||node.path!=="/shark-live")&&(admin ? node.path==="/" || node.path==="/settings" : !("master" in node) || master)).map(({path,label,icon:Icon})=><NavLink key={path} end={path==="/"} to={path} aria-label={label} onClick={()=>setOpen(false)}><Icon size={17}/><span>{label}</span></NavLink>)}
        </div>)}
      </nav>
      <div className="sidebar-foot"><CircleHelp size={16}/><Link to="/settings" onClick={()=>setOpen(false)}>Workspace settings</Link><Button variant="ghost" className="mobile-only" aria-label="Close navigation" onClick={()=>setOpen(false)}><X size={17}/></Button></div>
    </aside>
    <div className="surface"><header className="topbar">
      <div className="breadcrumbs"><Button className="mobile-only" variant="ghost" aria-label="Open navigation" onClick={()=>setOpen(true)}><Menu size={21}/></Button><span>Workspace</span><span>/</span><strong>{current}</strong></div>
      <div className="top-actions"><span className="mode"><i/>{mode === "demo" ? "DEMO MODE" : "TRADING WORKSPACE"}</span><Button variant="ghost" aria-label={theme==="light"?"Enable dark theme":"Enable light theme"} onClick={toggleTheme}>{theme==="light"?<Moon size={18}/>:<Sun size={18}/>}</Button>
        {!admin && <Link to="/notifications" aria-label="Notifications" className="icon-link"><Bell size={18}/></Link>}
        <Link to="/settings" className="avatar" aria-label="Profile settings"><span>{master?"MT":admin?"AD":"CL"}</span><ChevronDown size={13}/></Link>
      </div>
    </header>
    <main id="work" className="main">
      {admin && loc.pathname==="/" ? <div className="panel"><div className="panel-header"><h1>System health</h1></div><div className="empty"><Failure error={health.error}/>{health.data?.status === "ready" ? "Database and API are ready." : "Checking system health…"}</div></div>
      : <Routes>
        {!admin && <>
          <Route index element={<Dashboard auth={auth} master={master} online={online}/>} />
          <Route path="/accounts" element={<Accounts auth={auth} master={master} demo={mode==="demo"} aal={member.aal}/>} />
          <Route path="/accounts/:id" element={<Accounts auth={auth} master={master} demo={mode==="demo"} aal={member.aal}/>} />
          <Route path="/exchanges" element={<Exchange auth={auth} master={master} mode={mode} aal={member.aal}/>} />
          <Route path="/executions" element={<Executions auth={auth} master={master}/>} />
          <Route path="/orders" element={<Executions auth={auth} orders/>} />
          <Route path="/positions" element={<Positions auth={auth} master={master}/>} />
          <Route path="/latency" element={<Analytics auth={auth}/>} />
          <Route path="/pnl" element={<Reports auth={auth} pnl/>} />
          <Route path="/reports" element={<Reports auth={auth} master={master}/>} />
          <Route path="/notifications" element={<Events auth={auth} master={master}/>} />
        </>}
        {master && mode==="paper" && <Route path="/shark-live" element={<SharkLive auth={auth} aal={member.aal}/>}/>}
        {master && <><Route path="/terminal" element={<Terminal auth={auth} aal={member.aal}/>} /><Route path="/risk" element={<Risk auth={auth}/>} /><Route path="/audit" element={<Events auth={auth} audit/>} /></>}
        <Route path="/settings" element={<div className="settings-grid"><h1>Settings</h1><section className="panel"><div className="panel-header"><h2>Workspace</h2></div>
          <div className="form-stack padded"><p>{member.active.organization} · {name}</p>
          {member.memberships.length>1 && <label>Organization<select value={auth.org} onChange={(e)=>selectOrg(e.target.value)}>{member.memberships.map((m)=><option key={m.org_id} value={m.org_id}>{m.organization}</option>)}</select></label>}
          <div className="settings-row"><div><strong>Appearance</strong><p className="muted">Interface theme</p></div><Button onClick={toggleTheme}>{theme==="dark"?"Use light theme":"Use dark theme"}</Button></div>
          <ReportingSettings auth={auth}/>
          {mode==="demo" ? <Button onClick={demoSwitch}>Switch to {master?"client portal":"master trader"}</Button> : <Button onClick={()=>void signOut()}>Sign out</Button>}</div>
        </section>{mode==="paper" && <section className="panel"><div className="panel-header"><h2>Account security</h2></div><div className="padded"><p className="muted">Session assurance {member.aal}</p><Mfa/></div></section>}</div>} />
        <Route path="*" element={<Navigate to="/" replace/>}/>
      </Routes>}
    </main></div>
  </div>;
}
