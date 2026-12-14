import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import type { FormEvent, MouseEvent, ReactNode } from 'react';
import { ArrowRight, Eye, EyeOff, LogOut, Moon, Sun } from 'lucide-react';
import { AuthClient, validateRegistration } from './lib/auth';
import type { Language, Preferences, User } from './lib/auth';
import type { Theme } from './lib/preferences';
import { DashboardPage } from './dashboard';
const EditorPage = lazy(()=>import('./editor-page'));
const ReviewPage = lazy(()=>import('./review-page'));
const PracticePage = lazy(()=>import('./practice-page'));
const MentorPage = lazy(()=>import('./mentor-page'));
const InsightsPage = lazy(()=>import('./insights-page'));
const GitHubPage = lazy(()=>import('./github-page'));
import './learning.css';
import './intel-nav.css';

export function navigate(path: string, replace = false) {
  if (location.pathname + location.search === path && !location.hash) return;
  if (replace) history.replaceState(null, '', path); else history.pushState(null, '', path);
  window.dispatchEvent(new PopStateEvent('popstate'));
  window.scrollTo(0, 0);
}
export function RouteLink({ to, children, className }: { to: string; children: ReactNode; className?: string }) {
  function click(e: MouseEvent<HTMLAnchorElement>) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey || e.defaultPrevented) return;
    e.preventDefault(); navigate(to);
  }
  return <a href={to} className={className} onClick={click}>{children}</a>;
}
export function BrandLink() {
  return <RouteLink to="/" className="brand"><img src="/favicon.svg" alt="" width="36" height="36"/><span>CodeMentor<span className="accent"> AI</span></span></RouteLink>;
}
export function ThemeButton({ theme, toggle }: { theme: Theme; toggle: () => void }) {
  return <button type="button" className="icon-button" aria-label={`Switch to ${theme === 'dark' ? 'light' : 'dark'} theme`} onClick={toggle}>{theme === 'dark' ? <Sun size={19}/> : <Moon size={19}/>}</button>;
}
function message(error: unknown) { return error instanceof Error ? error.message : 'Something went wrong. Try again.'; }
export function AuthPage({ mode, client, theme, toggle, notice, initialEmail, onRegistered }: { mode: 'login'|'register'; client: AuthClient; theme: Theme; toggle: () => void; notice: string; initialEmail: string; onRegistered: (email: string) => void }) {
  const register = mode === 'register';
  const [name,setName] = useState(''); const [email,setEmail] = useState(initialEmail);
  const [password,setPassword] = useState(''); const [confirmation,setConfirmation] = useState('');
  const [visible,setVisible] = useState(false); const [confirmVisible,setConfirmVisible] = useState(false); const [busy,setBusy] = useState(false); const [error,setError] = useState('');
  const lock = useRef(false);
  async function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); if (lock.current) return; setError('');
    if (register) { const invalid = validateRegistration(name,email,password,confirmation); if (invalid) { setError(invalid); return; } }
    lock.current = true; setBusy(true);
    try {
      if (register) { await client.register(name,email,password); setPassword(''); setConfirmation(''); onRegistered(email.trim()); }
      else { await client.signIn(email,password); setPassword(''); navigate('/app',true); }
    } catch (err) { setError(message(err)); }
    finally { lock.current = false; setBusy(false); }
  }
  return <><header className="header"><div className="nav shell auth-nav"><BrandLink/><div className="auth-nav-right"><ThemeButton theme={theme} toggle={toggle}/><RouteLink className="button secondary auth-switch" to={register?'/login':'/register'}>{register?'Sign in':'Create account'}</RouteLink></div></div></header>
    <main id="main" className="auth-shell"><div className="auth-heading"><span className="eyebrow">YOUR LEARNING JOURNEY</span><h1>{register?'Start building better habits.':'Welcome back.'}</h1><p>{register?'Create your CodeMentor account.':'Sign in to your personal coding workspace.'}</p></div>
    <section className="auth-card" aria-labelledby="auth-title"><h2 id="auth-title">{register?'Create an account':'Sign in'}</h2><p className="auth-description">{register?'Learn with practice, feedback and reflection.':'Use your existing CodeMentor credentials.'}</p>
      {notice && <div className="auth-notice" role="status">{notice}</div>}{error && <div className="auth-error" role="alert">{error}</div>}
      <form className="auth-form" onSubmit={submit}>
        {register && <label>Display name<input autoComplete="name" name="display_name" value={name} onChange={e=>setName(e.target.value)} required maxLength={200} placeholder="Your name" disabled={busy}/></label>}
        <label>Email address<input type="email" autoComplete="email" name="email" value={email} onChange={e=>setEmail(e.target.value)} required maxLength={254} placeholder="you@example.com" disabled={busy}/></label>
        <div className="password-group"><label htmlFor="auth-password">Password</label><div className="password-field"><input id="auth-password" type={visible?'text':'password'} autoComplete={register?'new-password':'current-password'} name="password" value={password} onChange={e=>setPassword(e.target.value)} required maxLength={512} placeholder={register?'At least 15 characters':'Your password'} disabled={busy} aria-describedby={register?'password-policy':undefined}/><button type="button" aria-label={visible?'Hide password':'Show password'} className="password-toggle" onClick={()=>setVisible(v=>!v)}>{visible?<EyeOff size={18}/>:<Eye size={18}/>}</button></div></div>
        {register && <><small id="password-policy" className="field-help">Use 15–128 characters. A long passphrase works well.</small><div className="password-group"><label htmlFor="auth-confirmation">Confirm password</label><div className="password-field"><input id="auth-confirmation" name="confirmation" type={confirmVisible?'text':'password'} autoComplete="new-password" value={confirmation} onChange={e=>setConfirmation(e.target.value)} required maxLength={512} disabled={busy}/><button type="button" className="password-toggle" aria-label={confirmVisible?'Hide confirmation password':'Show confirmation password'} onClick={()=>setConfirmVisible(v=>!v)}>{confirmVisible?<EyeOff size={18}/>:<Eye size={18}/>}</button></div></div></>}
        <button className="button primary auth-submit" disabled={busy} type="submit">{busy?<><span className="auth-spinner"/> {register?'Creating account…':'Signing in…'}</>:<>{register?'Create account':'Sign in'} <ArrowRight size={17}/></>}</button>
      </form><p className="auth-bottom">{register?'Already have an account?':'New to CodeMentor?'} <RouteLink to={register?'/login':'/register'}>{register?'Sign in':'Create an account'}</RouteLink></p>
    </section><RouteLink to="/" className="back-home">Back to product overview</RouteLink></main></>;
}
function SettingsPage({ client, user }: { client: AuthClient; user: User }) {
  const [name,setName] = useState(user.display_name); const [prefs,setPrefs] = useState<Preferences|null>(null); const [languages,setLanguages] = useState<Language[]>([]);
  const [loading,setLoading] = useState(true); const [busy,setBusy] = useState(false); const [notice,setNotice] = useState(''); const [error,setError] = useState(''); const [reload,setReload] = useState(0);
  const lock=useRef(false);
  useEffect(()=>{let active=true;setLoading(true);setError('');Promise.all([client.request<{preferences:Preferences}>('/users/me/preferences'),client.request<{languages:Language[]}>('/languages')]).then(([p,l])=>{if(active){setPrefs(p.preferences);setLanguages(l.languages.filter(x=>x.execution_enabled && x.generation_enabled));}}).catch(err=>{if(active)setError(message(err));}).finally(()=>{if(active)setLoading(false);});return()=>{active=false;};},[client,reload]);
  async function saveProfile(e:FormEvent<HTMLFormElement>){e.preventDefault();if(lock.current)return;setError('');setNotice('');if(!name.trim()||Array.from(name.trim()).length>100){setError('Enter a display name of 1–100 characters.');return;}lock.current=true;setBusy(true);try{await client.updateName(name);setNotice('Profile saved.');}catch(err){setError(message(err));}finally{lock.current=false;setBusy(false);}}
  async function savePrefs(e:FormEvent<HTMLFormElement>){e.preventDefault();if(!prefs||lock.current)return;lock.current=true;setBusy(true);setError('');setNotice('');try{const result=await client.request<{preferences:Preferences}>('/users/me/preferences','PATCH',prefs);setPrefs(result.preferences);setNotice('Learning preferences saved.');}catch(err){setError(message(err));}finally{lock.current=false;setBusy(false);}}
  return <main className="shell account-main" id="main"><span className="eyebrow">YOUR ACCOUNT</span><h1>Settings</h1><p>Manage your profile and default learning preferences.</p>{notice&&<div className="auth-notice" role="status">{notice}</div>}{error&&<div className="auth-error" role="alert">{error}</div>}
    <div className="settings-grid"><section className="account-card"><h2>Profile</h2><form className="auth-form" onSubmit={saveProfile}><label>Display name<input value={name} onChange={e=>setName(e.target.value)} required disabled={busy}/></label><div className="account-email"><span id="account-email-label">Email</span><div className="account-email-value" aria-labelledby="account-email-label">{user.email}</div></div><button type="submit" className="button primary" disabled={busy}>Save profile</button></form></section>
    <section className="account-card"><h2>Learning preferences</h2>{loading?<p role="status">Loading preferences…</p>:!prefs?<><p>Preferences unavailable.</p><button className="button secondary" onClick={()=>setReload(n=>n+1)}>Retry</button></>:<form className="auth-form" onSubmit={savePrefs}>
      <label>Programming language<select value={prefs.preferred_language_id??''} disabled={busy} onChange={e=>setPrefs({...prefs,preferred_language_id:e.target.value?Number(e.target.value):null})}><option value="">No preference</option>{prefs.preferred_language_id!==null&&!languages.some(l=>l.id===prefs.preferred_language_id)&&<option value={prefs.preferred_language_id}>Previously selected (not enabled for practice)</option>}{languages.map(l=><option key={l.id} value={l.id}>{l.name}</option>)}</select></label>
      <label>Explanation language<select value={prefs.explanation_language} disabled={busy} onChange={e=>setPrefs({...prefs,explanation_language:e.target.value as Preferences['explanation_language']})}><option value="english">English</option><option value="telgish">Telgish</option></select></label>
      <label>Difficulty<select value={prefs.preferred_difficulty} disabled={busy} onChange={e=>setPrefs({...prefs,preferred_difficulty:e.target.value as Preferences['preferred_difficulty']})}>{['easy','medium','hard'].map(v=><option key={v} value={v}>{v[0].toUpperCase()+v.slice(1)}</option>)}</select></label>
      <label>Practice mode<select value={prefs.preferred_practice_mode} disabled={busy} onChange={e=>setPrefs({...prefs,preferred_practice_mode:e.target.value as Preferences['preferred_practice_mode']})}><option value="guided">Guided</option><option value="strict">Strict</option></select></label><button type="submit" className="button primary" disabled={busy}>Save preferences</button></form>}</section></div></main>;
}
export function AccountShell({ client, user, path, theme, toggle }: {client:AuthClient; user:User; path:string; theme:Theme; toggle:()=>void}) {
  const [busy,setBusy]=useState(false); const lock=useRef(false);
  const [menuOpen,setMenuOpen]=useState(false);const menuButton=useRef<HTMLButtonElement>(null);
  useEffect(()=>{setMenuOpen(false);},[path]);
  useEffect(()=>{if(!menuOpen)return;const close=(e:KeyboardEvent)=>{if(e.key==='Escape'){setMenuOpen(false);menuButton.current?.focus();}};window.addEventListener('keydown',close);return()=>window.removeEventListener('keydown',close);},[menuOpen]);
  async function logout(){if(lock.current)return;lock.current=true;setBusy(true);await client.signOut();navigate('/login',true);}
  return <><a href="#main" className="skip">Skip to content</a><header className="header"><div className="nav shell account-nav"><BrandLink/><button ref={menuButton} type="button" className="button secondary account-menu-toggle" aria-expanded={menuOpen} aria-controls="account-menu" onClick={()=>setMenuOpen(v=>!v)}>{menuOpen?'Close menu':'Menu'}</button><nav id="account-menu" className={menuOpen?'account-menu-open':''} aria-label="Application navigation" onClick={e=>{if((e.target as HTMLElement).closest('a'))setMenuOpen(false);}}><RouteLink to="/app" className={path==='/app'?'active-link':''}>Overview</RouteLink><RouteLink to="/app/editor" className={path==='/app/editor'?'active-link':''}>Playground</RouteLink><RouteLink to="/app/review" className={path==='/app/review'?'active-link':''}>Code review</RouteLink><RouteLink to="/app/practice" className={path==='/app/practice'?'active-link':''}>Practice</RouteLink><RouteLink to="/app/mentor" className={path==='/app/mentor'?'active-link':''}>Mentor</RouteLink><RouteLink to="/app/progress" className={path==='/app/progress'?'active-link':''}>Progress</RouteLink><RouteLink to="/app/github" className={path==='/app/github'?'active-link':''}>GitHub</RouteLink><RouteLink to="/app/settings" className={path==='/app/settings'?'active-link':''}>Settings</RouteLink></nav><div className="auth-nav-right"><ThemeButton theme={theme} toggle={toggle}/><button className="button secondary signout" aria-label={busy?'Signing out…':'Sign out'} disabled={busy} onClick={()=>void logout()}><LogOut size={17}/><span>{busy?'Signing out…':'Sign out'}</span></button></div></div></header>
    {path==='/app/editor'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading code playground…</p></main>}><EditorPage key={user.id} client={client} user={user} theme={theme}/></Suspense>:path==='/app/review'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading code review…</p></main>}><ReviewPage key={user.id} client={client} user={user} theme={theme}/></Suspense>:path==='/app/practice'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading practice…</p></main>}><PracticePage key={user.id} client={client} user={user} theme={theme}/></Suspense>:path==='/app/mentor'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading mentor…</p></main>}><MentorPage key={user.id} client={client}/></Suspense>:path==='/app/progress'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading progress…</p></main>}><InsightsPage key={user.id} client={client}/></Suspense>:path==='/app/github'?<Suspense fallback={<main className="shell account-main"><p role="status">Loading GitHub…</p></main>}><GitHubPage key={user.id} client={client} user={user}/></Suspense>:path==='/app/settings'?<SettingsPage client={client} user={user}/>:<DashboardPage key={user.id} client={client} user={user}/>}</>;
}
