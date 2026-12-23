import {useEffect,useState,type FormEvent} from 'react';
import {useNavigate} from 'react-router-dom';
import {activate,auth} from '@/lib/auth';
import {Button,Card,CardContent,CardHeader,CardTitle,Input} from '@/components/ui/Primitives';

export function SecureLogin(){
  const navigate=useNavigate();
  const [factor,setFactor]=useState('');
  const [qr,setQR]=useState('');
  const [notice,setNotice]=useState('');
  const [busy,setBusy]=useState(false);
  const [step,setStep]=useState<'login'|'forgot'|'reset'|'verify'>('login');
  useEffect(()=>{
    const sub=auth?.onAuthStateChange((event)=>{
      if(event==='PASSWORD_RECOVERY')setStep('reset');
    });
    return ()=>sub?.data.subscription.unsubscribe();
  },[]);
  async function submit(event:FormEvent<HTMLFormElement>){
    event.preventDefault();
    if(!auth || busy)return;
    const form=new FormData(event.currentTarget);
    const email=String(form.get('email')??'').trim();
    const password=String(form.get('password')??'');
    const org=String(form.get('organization')??'').trim();
    setBusy(true);
    setNotice('');
    try{
      if(step==='forgot'){
        const {error}=await auth.resetPasswordForEmail(email,{redirectTo:location.origin+'/login'});
        if(error)throw error;
        setNotice('Check your email for a recovery link.');
        setStep('login');
        return;
      }
      if(step==='reset'){
        const {error}=await auth.updateUser({password});
        if(error)throw error;
        await auth.signOut({scope:'local'});
        setStep('login');
        setNotice('Password updated. Sign in again.');
        return;
      }
      if(step==='verify'){
        const {data,error}=await auth.mfa.challengeAndVerify({factorId:factor,code:String(form.get('code'))});
        if(error)throw error;
        await activate(data.access_token,org);
        navigate('/',{replace:true});
        return;
      }
      const login=await auth.signInWithPassword({email,password});
      if(login.error)throw login.error;
      const factors=await auth.mfa.listFactors();
      if(factors.error)throw factors.error;
      const existing=factors.data.totp[0];
      if(existing)setFactor(existing.id);
      else{
        const {data,error}=await auth.mfa.enroll({factorType:'totp',issuer:'ApexSync'});
        if(error)throw error;
        setQR(data.totp.qr_code);
        setFactor(data.id);
      }
      setStep('verify');
    }catch(error){setNotice(error instanceof Error?error.message:'Authentication failed.')}
    finally{setBusy(false);}
  }
  return <main className="min-h-screen grid place-items-center bg-background p-4">
    <Card className="w-full max-w-md"><CardHeader><CardTitle>ApexSync</CardTitle></CardHeader>
    <CardContent><form onSubmit={submit} className="space-y-4">
      {notice&&<p role="status">{notice}</p>}
      {(step==='login'||step==='forgot')&&<label>Email<Input name="email" type="email" required autoComplete="username"/></label>}
      {(step==='login'||step==='reset')&&<label>{step==='reset'?'New password':'Password'}<Input name="password" type="password" required autoComplete={step==='reset'?'new-password':'current-password'}/></label>}
      {step==='verify'&&<>
        {qr&&<><p>Scan this code in your authenticator app.</p><img src={qr} alt="Authenticator enrollment" className="w-48 mx-auto bg-white"/></>}
        <label>Authenticator code<Input name="code" inputMode="numeric" pattern="[0-9]{6}" autoComplete="one-time-code" required/></label>
        <label>Organization ID (optional)<Input name="organization"/></label>
      </>}
      <Button type="submit" disabled={busy}>{({login:'Sign in',forgot:'Send recovery link',reset:'Update password',verify:'Verify and continue'})[step]}</Button>
      <Button type="button" variant="ghost" disabled={busy} onClick={()=>{
        setQR('');setNotice('');setStep(step==='login'?'forgot':'login');
      }}>{step==='login'?'Forgot password?':'Back to login'}</Button>
    </form></CardContent></Card>
  </main>;
}
