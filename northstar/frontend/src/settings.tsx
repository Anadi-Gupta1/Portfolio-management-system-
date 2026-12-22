import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { Auth, Preferences } from "./api";
import { request, useData } from "./api";
import { Switch } from "./components/ui/switch";
import { Failure } from "./components/ui/primitives";

const zones=["Asia/Kolkata","UTC","America/New_York","Europe/London","Asia/Singapore"];

export function ReportingSettings({auth}:{auth:Auth}) {
  const preferences=useData<Preferences>("/settings",auth);
  const qc=useQueryClient();
  const save=useMutation({
    mutationFn:(patch:Partial<Preferences>)=>request("/settings",auth,{method:"PATCH",body:JSON.stringify(patch)}),
    onSuccess:()=>qc.invalidateQueries({queryKey:["data",auth.org]}),
  });
  return <>
    <label>Reporting time zone<select value={preferences.data?.report_timezone??"Asia/Kolkata"} disabled={!preferences.data||save.isPending}
      onChange={(e)=>save.mutate({report_timezone:e.target.value})}>{zones.map((zone)=><option key={zone}>{zone}</option>)}</select></label>
    <div className="switch-row"><span>In-app notifications</span><Switch aria-label="In-app notifications" checked={preferences.data?.in_app??true}
      disabled={!preferences.data||save.isPending} onCheckedChange={(in_app)=>save.mutate({in_app})}/></div>
    <Failure error={preferences.error||save.error}/>
  </>;
}
