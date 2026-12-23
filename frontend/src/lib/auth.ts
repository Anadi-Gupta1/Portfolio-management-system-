import {createClient} from '@supabase/supabase-js';
import {useAppStore, type AuthUser} from '@/stores/useAppStore';
import {apiRequest} from './api';

const url=import.meta.env.VITE_SUPABASE_URL;
const key=import.meta.env.VITE_SUPABASE_PUBLISHABLE_KEY;
export const auth=url && key ? createClient(url,key,{
  auth:{persistSession:false,autoRefreshToken:true,detectSessionInUrl:true}
}).auth : null;

export async function activate(token:string,organization:string) {
  const result=await apiRequest<AuthUser & {user_id:string}>('/auth/me',{
    headers:{Authorization:'Bearer '+token,'X-Organization':organization}
  });
  useAppStore.getState().setSession({...result,id:result.user_id},token);
}
auth?.onAuthStateChange((event,session)=>{
  const state=useAppStore.getState();
  if(event==='SIGNED_OUT') state.logout();
  if(event==='TOKEN_REFRESHED' && session && state.user?.id===session.user.id){
    state.setSession(state.user,session.access_token);
  }
});
