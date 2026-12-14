import { StrictMode, useEffect, useState, useSyncExternalStore } from 'react';
import { createRoot } from 'react-dom/client';
import { ArrowRight, BookOpen, Braces, ChartNoAxesCombined, GitPullRequest, CodeXml, Sparkles, Terminal } from 'lucide-react';
import '@fontsource/inter/400.css';
import '@fontsource/inter/500.css';
import '@fontsource/inter/600.css';
import '@fontsource/inter/700.css';
import '@fontsource/jetbrains-mono/400.css';
import { parseTheme, THEME_KEY } from './lib/preferences';
import type { Theme } from './lib/preferences';
import './styles.css';
import './auth.css';
import { AuthClient } from './lib/auth';
import { AccountShell, AuthPage, RouteLink, ThemeButton, navigate } from './auth-ui';

function Brand() {
  return <a className="brand" href="#top" aria-label="CodeMentor AI home"><img src="/favicon.svg" alt="" width="36" height="36"/><span>CodeMentor<span className="accent"> AI</span></span></a>;
}
const sourceLines = [
  ['def ', 'solve(nums):'],
  ['', '  total = 0'],
  ['  for ', 'n in nums:'],
  ['    if ', 'n % 2 == 0:'],
  ['', '      total += n'],
  ['  return ', 'total'],
  ['', ''],
  ['', 'print(solve([2, 3, 4]))'],
];
function WorkspacePreview() {
  return <figure className="workspace-preview" aria-labelledby="preview-caption">
    <figcaption id="preview-caption" className="preview-caption"><span><span className="status-dot"/> INSIDE CODEMENTOR</span><span>Illustrative workspace</span></figcaption>
    <div className="preview-window">
      <div className="preview-header"><div className="window-title"><img src="/favicon.svg" width="22" height="22" alt=""/><span>Practice Arena</span></div><span className="preview-mode">Guided mode</span></div>
      <div className="preview-body">
        <div className="preview-problem"><div className="panel-title"><BookOpen size={13}/> Description</div><div className="problem-content"><span className="tag easy">Easy</span><h2>Sum of multiples</h2><p>Return the sum of all integers divisible by 2.</p><div className="example"><small>EXAMPLE</small><code>Input: [2, 3, 4]<br/>Output: 6</code></div><div className="problem-topic">Arrays · Loops</div></div></div>
        <div className="preview-editor"><div className="panel-title editor-title"><span><CodeXml size={14}/> solution.py</span><span className="muted">Python</span></div><div className="code-lines">{sourceLines.map(([keyword,tail],i)=><div className="code-line" key={i}><span className="line-number" aria-hidden="true">{i+1}</span><code><span className="syntax">{keyword}</span>{tail || (keyword ? '' : ' ')}</code></div>)}</div><div className="test-preview"><span className="test-label"><Terminal size={13}/> Test result · example</span><span className="test-success"><span>✓</span> Accepted</span><div className="test-detail"><span>Expected: 6</span><span>Output: 6</span></div></div></div>
      </div>
      <div className="mentor-preview"><span className="mentor-icon"><Sparkles size={18}/></span><div><strong>AI Mentor</strong><p>Use the modulo operator to check divisibility before adding a number to your total.</p></div><span className="mentor-label">Sample hint</span></div>
      <div className="preview-status"><span>Python</span><span>UTF-8</span><span>2 spaces</span></div>
    </div>
  </figure>;
}
const smallFeatures = [
  { icon: Sparkles, title: 'Personal AI mentor', text: 'Ask about concepts, debug with context and get progressive hints in guided practice.', label: 'Understand the why' },
  { icon: ChartNoAxesCombined, title: 'Learning intelligence', text: 'Track your own activity, streaks, topic performance and recurring mistakes.', label: 'See your progress' },
  { icon: BookOpen, title: 'Your problem library', text: 'Revisit your generated challenges and build a consistent learning routine.', label: 'Practice again' },
  { icon: GitPullRequest, title: 'GitHub integration', text: 'Import repository files and publish eligible solutions through approved draft pull requests.', label: 'Connect your work' },
];
function FeatureShowcase() {
  return <section id="features" className="section" aria-labelledby="features-title">
    <div className="section-heading"><div><span className="eyebrow">THE LEARNING WORKSPACE</span><h2 id="features-title">One place to get better at code.</h2></div><p>From your first attempt to a verified improvement, keep your learning connected.</p></div>
    <div className="feature-grid">
      <article className="feature feature-large"><div className="feature-content"><span className="feature-icon"><Terminal size={22}/></span><span className="feature-kicker">01 / PRACTICE</span><h3>Challenges that meet you where you are.</h3><p>Choose a language, topic and difficulty. Generate validated problems and test your approach in guided or strict practice.</p></div><div className="mini-panel" aria-label="Illustrative problem library"><div className="mini-heading"><span>Problem library</span><span className="muted">Example</span></div>{[['Sum of multiples','Easy'],['Prefix modulo','Medium'],['Sliding window maximum','Medium']].map(([name,level])=><div className="mini-row" key={name}><span className="mini-problem"><span className="problem-marker"/>{name}</span><span className={`difficulty ${level.toLowerCase()}`}>{level}</span></div>)}</div></article>
      <article className="feature feature-large"><div className="feature-content"><span className="feature-icon"><CodeXml size={22}/></span><span className="feature-kicker">02 / IMPROVE</span><h3>Feedback you can actually learn from.</h3><p>Understand code findings, compare suggested corrections and see what execution verification can confirm.</p></div><div className="mini-panel diff-panel" aria-label="Illustrative code review"><div className="mini-heading"><span>Suggested correction</span><span className="muted">Example</span></div><code className="diff-remove">− def add(x, items=[]):</code><code className="diff-add">+ def add(x, items=None):</code><code className="diff-add">+   if items is None:</code><code className="diff-add">+     items = []</code><div className="mini-note">Avoid shared mutable default arguments.</div></div></article>
      {smallFeatures.map(({icon:Icon,title,text,label})=><article className="feature feature-small" key={title}><span className="feature-icon"><Icon size={21}/></span><h3>{title}</h3><p>{text}</p><span className="feature-label">{label}</span></article>)}
    </div>
  </section>;
}
function Landing({theme,toggle,authenticated}: {theme:Theme;toggle:()=>void;authenticated:boolean}) {
  return <>
    <a href="#main" className="skip">Skip to content</a>
    <header id="top" className="header"><div className="nav shell"><Brand/><nav aria-label="Public navigation"><a href="#features">Features</a><a href="#workflow">How it works</a></nav><ThemeButton theme={theme} toggle={toggle}/>{authenticated?<RouteLink to="/app" className="button primary nav-auth-cta">Dashboard</RouteLink>:<><RouteLink to="/login" className="nav-signin">Sign in</RouteLink><RouteLink to="/register" className="button primary nav-auth-cta">Get started</RouteLink></>}</div></header>
    <main id="main" className="shell">
      <section className="hero" aria-labelledby="hero-title"><div className="hero-copy"><span className="eyebrow hero-eyebrow"><span className="status-dot"/> PRACTICE. LEARN. MASTER.</span><h1 id="hero-title">Write code.<br/>Understand it.<br/><span className="accent">Get better.</span></h1><p>A focused space for coding practice, thoughtful AI feedback and measurable progress. Build real programming skills, one challenge at a time.</p><div className="hero-actions"><RouteLink className="button primary" to={authenticated?'/app':'/register'}>{authenticated?'Open workspace':'Start learning'} <ArrowRight size={18}/></RouteLink><a className="button secondary" href="#workflow">How it works</a></div><div className="languages"><Braces size={18}/><span>Python</span><span className="language-dot">·</span><span>Go</span><span className="language-dot">·</span><span>JavaScript</span></div></div><WorkspacePreview/></section>
      <div className="value-strip" aria-label="Learning approach"><div><span className="value-index">01</span><span><strong>Write real code</strong><small>Practice with validated problems</small></span></div><div><span className="value-index">02</span><span><strong>Understand mistakes</strong><small>Get contextual feedback</small></span></div><div><span className="value-index">03</span><span><strong>Build consistency</strong><small>Track your own learning activity</small></span></div></div>
      <FeatureShowcase/>
      <section id="workflow" className="section workflow" aria-labelledby="workflow-title"><div className="section-heading"><div><span className="eyebrow">YOUR LEARNING LOOP</span><h2 id="workflow-title">Practice with purpose.</h2></div><p>Keep the focus on learning, not on navigating tools.</p></div><div className="steps">{[['01','Choose a challenge','Pick a supported language, topic and difficulty.'],['02','Write and test','Work through the problem and test your approach.'],['03','Reflect and improve','Review feedback and track learning over time.']].map(([n,title,description])=><article key={n}><span className="step-number">{n}</span><h3>{title}</h3><p>{description}</p></article>)}</div><div className="closing"><div><span className="eyebrow">BUILD THE HABIT</span><h2>Small steps. Stronger skills.</h2><p>Make your next practice session count.</p></div><RouteLink className="button primary" to={authenticated?'/app':'/register'}>{authenticated?'Open workspace':'Create an account'} <ArrowRight size={17}/></RouteLink></div></section>
    </main><footer className="shell footer"><Brand/><span>Practice. Learn. Master.</span><span>Built for focused learning</span></footer>
  </>;
}
let sessionStorageRef: Storage | null = null;
try { sessionStorageRef = window.sessionStorage; } catch { /* private storage unavailable */ }
const auth = new AuthClient(window.fetch.bind(window), sessionStorageRef);
function App() {
  const [theme,setTheme] = useState<Theme>(()=>{try{return parseTheme(localStorage.getItem(THEME_KEY));}catch{return 'dark';}});
  useEffect(()=>{document.documentElement.dataset.theme=theme;try{localStorage.setItem(THEME_KEY,theme);}catch{/* storage may be disabled */}},[theme]);
  const toggle=()=>setTheme(t=>t==='dark'?'light':'dark');
  const [path,setPath]=useState(location.pathname.replace(/\/$/,'')||'/');
  const [registeredEmail,setRegisteredEmail]=useState('');
  const session=useSyncExternalStore(auth.subscribe,auth.snapshot);
  useEffect(()=>{const change=()=>setPath(location.pathname.replace(/\/$/,'')||'/');window.addEventListener('popstate',change);void auth.restore();return()=>window.removeEventListener('popstate',change);},[]);
  useEffect(()=>{if(session.status==='authenticated')setRegisteredEmail('');},[session.status]);
  const authPage=path==='/login'||path==='/register';
  const protectedPage=path==='/app'||path.startsWith('/app/');
  useEffect(()=>{if(session.status==='anonymous'&&protectedPage)navigate('/login',true);else if(session.status==='authenticated'&&authPage)navigate('/app',true);},[session.status,authPage,protectedPage]);
  useEffect(()=>{document.title=path==='/'?'CodeMentor AI — Practice. Learn. Master.':`${path==='/login'?'Sign in':path==='/register'?'Create account':path==='/app/settings'?'Settings':path==='/app/editor'?'Code playground':path==='/app/review'?'AI code review':path==='/app/practice'?'Practice arena':path==='/app/mentor'?'AI mentor':path==='/app/progress'?'Progress analytics':path==='/app/github'?'GitHub integration':'Workspace'} · CodeMentor AI`;},[path]);
  if(path==='/')return <Landing theme={theme} toggle={toggle} authenticated={session.status==='authenticated'}/>;
  if((authPage||protectedPage)&&session.status==='loading')return <main className="auth-shell"><p role="status">Checking your session…</p></main>;
  if(protectedPage&&session.status!=='authenticated')return <main className="auth-shell"><p role="status">Sign in required.</p><RouteLink to="/login">Sign in</RouteLink></main>;
  if(authPage&&session.status==='authenticated')return <main className="auth-shell"><p role="status">Opening your workspace…</p></main>;
  if(authPage)return <AuthPage key={path} mode={path==='/login'?'login':'register'} client={auth} theme={theme} toggle={toggle} notice={path==='/login'&&registeredEmail?'Account created. Sign in to continue.':session.notice} initialEmail={path==='/login'?registeredEmail:''} onRegistered={email=>{setRegisteredEmail(email);navigate('/login',true);}}/>;
  if((path==='/app'||path==='/app/settings'||path==='/app/editor'||path==='/app/review'||path==='/app/practice'||path==='/app/mentor'||path==='/app/progress'||path==='/app/github')&&session.user)return <AccountShell client={auth} user={session.user} path={path} theme={theme} toggle={toggle}/>;
  return <main className="auth-shell"><h1>Page not found</h1><RouteLink className="button secondary" to="/">Return home</RouteLink></main>;
}
const root = document.getElementById('root');
if (!root) throw new Error('Missing application root');
createRoot(root).render(<StrictMode><App/></StrictMode>);
