import React, { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useForm } from 'react-hook-form';
import { zodResolver } from '@hookform/resolvers/zod';
import { z } from 'zod';
import { Eye, EyeOff, Lock, ShieldCheck, Sun, Moon } from 'lucide-react';
import { useAppStore, type UserRole } from '@/stores/useAppStore';
import { apiRequest } from '@/lib/api';
import { Button, Card, CardContent, CardHeader, CardTitle, Input, Badge } from '@/components/ui/Primitives';

const loginSchema = z.object({
  email: z.string().email('Please enter a valid email address'),
  password: z.string().min(6, 'Password must be at least 6 characters'),
  mfaCode: z.string().optional(),
  rememberSession: z.boolean().optional(),
});

type LoginFormValues = z.infer<typeof loginSchema>;

export const LoginPage: React.FC = () => {
  const navigate = useNavigate();
  const { setSession, theme, toggleTheme, addToast } = useAppStore();
  const [showPassword, setShowPassword] = useState(false);
  const [showMFA, setShowMFA] = useState(false);
  const [authError, setAuthError] = useState<string | null>(null);
  const [forgotNotice, setForgotNotice] = useState(false);

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<LoginFormValues>({
    resolver: zodResolver(loginSchema),
    defaultValues: { email: '', password: '', rememberSession: true },
  });

  const onSubmit = async (values: LoginFormValues) => {
    setAuthError(null);
    try {
      const res = await apiRequest<{
        access_token: string;
        user: {
          id: string;
          email: string;
          role: UserRole;
          org_id: string;
          client_id?: string;
          trading_mode: 'DEMO' | 'PAPER' | 'LIVE';
        };
      }>('/auth/login', {
        method: 'POST',
        body: JSON.stringify({ email: values.email, password: values.password }),
      });
      setSession(res.user, res.access_token);
      navigate('/');
    } catch (err) {
      setAuthError(err instanceof Error ? err.message : 'Authentication failed. Check credentials or use DEMO Mode below.');
    }
  };

  const enterDemoMode = (role: UserRole) => {
    setSession(
      {
        id: `demo-${role}`,
        email: role === 'client' ? 'aarav.mehta@client.demo' : 'master@apexsync.demo',
        role,
        org_id: 'org-default',
        client_id: role === 'client' ? 'client-01' : undefined,
        trading_mode: 'DEMO',
      },
      `demo-local-token-${role}`,
    );
    addToast({ title: `Entered DEMO Mode (${role})`, description: 'Using isolated simulated market data.', variant: 'default' });
    navigate('/');
  };

  return (
    <div className="flex min-h-screen flex-col items-center justify-center bg-background p-4">
      <div className="absolute right-4 top-4">
        <Button variant="outline" size="sm" onClick={toggleTheme} aria-label="Toggle theme">
          {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
        </Button>
      </div>

      <Card className="w-full max-w-md">
        <CardHeader className="space-y-2 text-center">
          <div className="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-primary text-primary-foreground">
            <ShieldCheck className="h-6 w-6" />
          </div>
          <CardTitle className="text-xl font-bold">ApexSync Trading Platform</CardTitle>
          <p className="text-xs text-muted-foreground">Multi-Client Automated Crypto Execution & Risk Control</p>
        </CardHeader>

        <CardContent className="space-y-4">
          {authError && (
            <div className="rounded-lg border border-rose-500/40 bg-rose-500/10 p-3 text-xs text-rose-500" role="alert">
              {authError}
            </div>
          )}

          {forgotNotice && (
            <div className="rounded-lg border border-primary/40 bg-primary/10 p-3 text-xs text-foreground">
              Password resets are handled via your Supabase Auth email recovery link. Contact your organization administrator if MFA reset is needed.
            </div>
          )}

          <form onSubmit={handleSubmit(onSubmit)} className="space-y-3" noValidate>
            <div>
              <label htmlFor="email" className="mb-1 block text-xs font-medium text-foreground">
                Email Address
              </label>
              <Input id="email" type="email" placeholder="trader@firm.com" {...register('email')} />
              {errors.email && <p className="mt-1 text-xs text-rose-500">{errors.email.message}</p>}
            </div>

            <div>
              <label htmlFor="password" className="mb-1 block text-xs font-medium text-foreground">
                Password
              </label>
              <div className="relative">
                <Input
                  id="password"
                  type={showPassword ? 'text' : 'password'}
                  placeholder="••••••••"
                  {...register('password')}
                />
                <button
                  type="button"
                  onClick={() => setShowPassword(!showPassword)}
                  className="absolute right-2.5 top-2.5 text-muted-foreground hover:text-foreground"
                  aria-label="Toggle password visibility"
                >
                  {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                </button>
              </div>
              {errors.password && <p className="mt-1 text-xs text-rose-500">{errors.password.message}</p>}
            </div>

            {showMFA && (
              <div>
                <label htmlFor="mfaCode" className="mb-1 block text-xs font-medium text-foreground">
                  MFA Verification Code
                </label>
                <Input id="mfaCode" type="text" placeholder="6-digit authenticator code" {...register('mfaCode')} />
              </div>
            )}

            <div className="flex items-center justify-between text-xs">
              <label className="flex items-center gap-2 text-muted-foreground">
                <input type="checkbox" {...register('rememberSession')} className="rounded border-border" />
                Remember session
              </label>
              <div className="flex items-center gap-3">
                <button type="button" onClick={() => setShowMFA(!showMFA)} className="text-primary hover:underline">
                  {showMFA ? 'Hide MFA' : 'Have MFA?'}
                </button>
                <button type="button" onClick={() => setForgotNotice(true)} className="text-primary hover:underline">
                  Forgot password?
                </button>
              </div>
            </div>

            <Button type="submit" className="w-full" disabled={isSubmitting}>
              <Lock className="h-4 w-4" />
              {isSubmitting ? 'Signing in...' : 'Sign In'}
            </Button>
          </form>

          <div className="border-t border-border pt-4">
            <div className="mb-2 flex items-center justify-between">
              <span className="text-xs font-medium text-muted-foreground">Sandbox Preview</span>
              <Badge variant="outline">DEMO MODE ONLY</Badge>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => enterDemoMode('master_trader')}>
                Demo: Master Trader
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => enterDemoMode('client')}>
                Demo: Client Portal
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </div>
  );
};
