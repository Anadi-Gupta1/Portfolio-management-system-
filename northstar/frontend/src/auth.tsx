import { useEffect, useState } from "react";
import type { FormEvent } from "react";
import { Eye, EyeOff, Orbit } from "lucide-react";
import type { Session } from "@supabase/supabase-js";
import { supabase } from "./api";
import { Button, Failure } from "./components/ui/primitives";

export function useSession() {
  const [session, setSession] = useState<Session | null>(null);
  useEffect(() => {
    if (!supabase) return;
    const { data } = supabase.auth.onAuthStateChange((_event, value) => setSession(value));
    return () => data.subscription.unsubscribe();
  }, []);
  return session;
}

export function SignIn() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [visible, setVisible] = useState(false);
  const [reset, setReset] = useState(false);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!supabase) return;
    setBusy(true); setError(null); setNotice("");
    try {
      const result = reset
        ? await supabase.auth.resetPasswordForEmail(email, { redirectTo: window.location.origin + "/reset" })
        : await supabase.auth.signInWithPassword({ email, password });
      if (result.error) throw result.error;
      if (reset) setNotice("If the account exists, a reset link will arrive by email.");
    } catch (e) { setError(e as Error); } finally { setBusy(false); }
  }
  return <div className="auth-page"><div className="auth-card">
    <div className="brand auth-brand"><span className="brand-mark"><Orbit size={22} /></span> Northstar</div>
    <h1>{reset ? "Reset password" : "Sign in"}</h1>
    <p className="muted">Trading operations workspace</p>
    {!supabase ? <p className="failure">This deployment has no Supabase Auth configuration.</p> : <form className="form-stack" onSubmit={submit}>
      <label>Email<input type="email" autoComplete="email" required value={email} onChange={(e) => setEmail(e.target.value)} /></label>
      {!reset && <label>Password<div className="password-field"><input type={visible ? "text" : "password"} autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
        <Button variant="ghost" onClick={() => setVisible(!visible)} aria-label={visible ? "Hide password" : "Show password"}>{visible ? <EyeOff size={17} /> : <Eye size={17} />}</Button></div></label>}
      <Failure error={error} />{notice && <p role="status">{notice}</p>}
      <Button variant="primary" type="submit" disabled={busy}>{busy ? "Please wait…" : reset ? "Send reset link" : "Sign in"}</Button>
      <Button variant="ghost" onClick={() => { setReset(!reset); setError(null); }}>{reset ? "Back to sign in" : "Forgot password?"}</Button>
    </form>}
  </div></div>;
}

export function ResetPassword() {
  const [error, setError] = useState<Error | null>(null);
  const [password, setPassword] = useState("");
  const [ready, setReady] = useState(false);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!supabase) return;
    const fragment = new URLSearchParams(location.hash.slice(1));
    if (!fragment.has("access_token") || !fragment.has("refresh_token")) return;
    const access_token = fragment.get("access_token")!;
    const refresh_token = fragment.get("refresh_token")!;
    history.replaceState(null, "", "/reset");
    void supabase.auth.setSession({access_token, refresh_token}).then(({ error }) => { setError(error); setReady(!error); });
  }, []);
  async function save(event: FormEvent) {
    event.preventDefault();
    if (!supabase || !ready) return;
    setBusy(true);
    const result = await supabase.auth.updateUser({ password });
    setBusy(false);
    if (result.error) { setError(result.error); return; }
    await supabase.auth.signOut();
    window.location.assign("/");
  }
  return <div className="auth-page"><form className="auth-card form-stack" onSubmit={save}><h1>Choose a new password</h1>
    <Failure error={error} />{!ready && <p>Open the recovery link from your email to continue.</p>}
    <label>New password<input type="password" minLength={12} autoComplete="new-password" required value={password} onChange={(e) => setPassword(e.target.value)} /></label>
    <Button type="submit" variant="primary" disabled={!ready || busy}>Save password</Button><a href="/">Return to sign in</a>
  </form></div>;
}

export function Mfa() {
  const [code, setCode] = useState("");
  const [setup, setSetup] = useState<{ id: string; uri: string; secret: string } | null>(null);
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<Error | null>(null);
  async function enroll() {
    if (!supabase) return;
    setBusy(true);setError(null);setNotice("");
    try {
      const r = await supabase.auth.mfa.enroll({ factorType: "totp", friendlyName: "Northstar" });
      if (r.error) throw r.error;
      setSetup({ id:r.data.id, uri:r.data.totp.uri, secret:r.data.totp.secret });
    } catch (e) { setError(e as Error); } finally { setBusy(false); }
  }
  async function verify(event: FormEvent) {
    event.preventDefault();
    if (!supabase) return;
    setBusy(true);setError(null);
    try {
      const factors = await supabase.auth.mfa.listFactors();
      if (factors.error) throw factors.error;
      const factor = setup?.id || factors.data.totp[0]?.id;
      if (!factor) throw new Error("Set up an authenticator first.");
      const r = await supabase.auth.mfa.challengeAndVerify({ factorId: factor, code });
      if (r.error) throw r.error;
      setNotice("Authenticator verified.");setSetup(null);setCode("");
    } catch (e) {setError(e as Error);} finally {setBusy(false);}
  }
  return <form className="form-stack" onSubmit={verify}>
    {setup && <p>Add this key to your authenticator app and enter the current code. <code>{setup.secret}</code></p>}
    <label>Authenticator code<input inputMode="numeric" pattern="[0-9]{6}" autoComplete="one-time-code" required value={code} onChange={(e) => setCode(e.target.value)} /></label>
    <div className="actions"><Button type="submit" variant="primary" disabled={busy}>Verify code</Button><Button onClick={() => void enroll()} disabled={busy || !!setup}>Set up authenticator</Button></div>
    <Failure error={error} />{notice && <p role="status">{notice}</p>}
  </form>;
}
