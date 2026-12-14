import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import { Activity, CalendarDays, CheckCircle, Flame, RefreshCw, Settings, Target } from 'lucide-react';
import { ApiError } from './lib/auth';
import type { AuthClient, User } from './lib/auth';
import { activityLabel, calendarWeeks, monthLabels, validateDashboard } from './lib/dashboard';
import type { ActivityDay, Dashboard, Heatmap } from './lib/dashboard';
import './dashboard.css';
const format=(n:number)=>n.toLocaleString('en-US');
function HeatmapCard({data}:{data:Heatmap}){
  const weeks=calendarWeeks(data),months=monthLabels(weeks);
  const [selected,setSelected]=useState(data.window.through);
  const day=data.daily.find(d=>d.day===selected)??data.daily[data.daily.length-1];
  const scroll=useRef<HTMLDivElement>(null);
  const refs=useRef(new Map<string,HTMLButtonElement>());
  const currentDay=useRef(day.day);currentDay.current=day.day;
  function reveal(date:string){
    const viewport=scroll.current,cell=refs.current.get(date);if(!viewport||!cell)return;
    const outer=viewport.getBoundingClientRect(),inner=cell.getBoundingClientRect();
    if(inner.left<outer.left+4)viewport.scrollLeft+=inner.left-outer.left-4;
    else if(inner.right>outer.right-4)viewport.scrollLeft+=inner.right-outer.right+4;
  }
  // Resize after a desktop-to-mobile transition must keep the selected date in view.
  useLayoutEffect(()=>{
    const el=scroll.current;if(!el)return;
    el.scrollLeft=el.scrollWidth;
    const observer=new ResizeObserver(()=>reveal(currentDay.current));observer.observe(el);
    return()=>observer.disconnect();
  },[data.window.through]);
  function choose(index:number){const next=data.daily[Math.max(0,Math.min(364,index))];setSelected(next.day);reveal(next.day);}
  const selectedIndex=data.daily.findIndex(d=>d.day===day.day);
  function keys(e:KeyboardEvent<HTMLButtonElement>,d:ActivityDay){
    const delta:Record<string,number>={ArrowUp:-1,ArrowDown:1,ArrowLeft:-7,ArrowRight:7,Home:-365,End:365};
    if(!(e.key in delta))return;e.preventDefault();const i=data.daily.findIndex(x=>x.day===d.day),next=data.daily[Math.max(0,Math.min(364,i+delta[e.key]))];setSelected(next.day);refs.current.get(next.day)?.focus();
  }
  return <section className="dash-panel heatmap-panel" aria-labelledby="heat-title"><div className="dash-panel-head"><div><span className="dash-kicker">CONSISTENCY</span><h2 id="heat-title">Learning activity</h2><p>{format(data.summary.total_activity)} activities in the last 365 days · All languages · UTC</p></div><CalendarDays size={22} aria-hidden="true"/></div>
    <div className="heat-scroll" ref={scroll} role="region" aria-label="Learning activity calendar, scroll horizontally to see more dates"><div className="heat-inner"><div className="heat-months" style={{gridTemplateColumns:`repeat(${weeks.length},var(--heat-step))`}}>{months.map(m=><span key={m.column} style={{gridColumn:m.column}}>{m.label}</span>)}</div><div className="heat-body"><div className="heat-weekdays"><span>Mon</span><span>Wed</span><span>Fri</span></div><div className="heat-grid" style={{gridTemplateColumns:`repeat(${weeks.length},var(--heat-step))`}}>{weeks.flatMap((week,w)=>week.map((d,i)=>d?<button key={d.day} type="button" className={`heat-cell level-${d.level}${day.day===d.day?' selected':''}`} aria-label={activityLabel(d)} aria-pressed={day.day===d.day} tabIndex={day.day===d.day?0:-1} title={activityLabel(d)} onMouseEnter={()=>setSelected(d.day)} onFocus={()=>setSelected(d.day)} onClick={()=>setSelected(d.day)} onKeyDown={e=>keys(e,d)} ref={el=>{if(el)refs.current.set(d.day,el);else refs.current.delete(d.day);}}/>:<span key={`${w}-${i}`} className="heat-blank" aria-hidden="true"/>))}</div></div></div></div>
    <div className="heat-controls"><span>Scroll to explore all 365 days.</span><div className="heat-nav"><button type="button" onClick={()=>choose(selectedIndex-1)} disabled={selectedIndex===0} aria-label="Previous activity day">‹</button><button type="button" onClick={()=>choose(selectedIndex+1)} disabled={selectedIndex===364} aria-label="Next activity day">›</button><button type="button" onClick={()=>choose(364)}>Latest</button></div></div><div className="heat-footer"><span>One square = one UTC day</span><div className="heat-legend">Less{[0,1,2,3,4].map(n=><span className={`heat-cell level-${n}`} key={n} aria-label={`Intensity ${n}`}/>)}More</div></div>
    <div className="heat-detail" aria-live="off"><strong>{day.day} UTC</strong><span>{format(day.activity_count)} activities</span><span>{format(day.attempts)} attempts</span><span>{format(day.accepted)} accepted</span><span>{format(day.reviews)} reviews</span></div>
    <div className="heat-summary"><div><span>Active days</span><strong>{format(data.summary.active_days)}</strong></div><div><span>Current streak</span><strong>{format(data.summary.current_streak)} <small>days</small></strong></div><div><span>Longest streak</span><strong>{format(data.summary.longest_streak)} <small>days</small></strong></div></div>
  </section>;
}
export function DashboardPage({client,user}:{client:AuthClient;user:User}){
  const [data,setData]=useState<{dashboard:Dashboard;heatmap:Heatmap}|null>(null);const [busy,setBusy]=useState(true);const [error,setError]=useState('');const [strict,setStrict]=useState(false);const [revision,setRevision]=useState(0);
  useEffect(()=>{let active=true;setData(null);setBusy(true);setError('');setStrict(false);
    Promise.all([client.request<Dashboard>('/progress/dashboard?days=30&language=all'),client.request<Heatmap>('/progress/heatmap')]).then(([d,h])=>{validateDashboard(d);calendarWeeks(h);if(active)setData({dashboard:d,heatmap:h});}).catch(err=>{if(active){setStrict(err instanceof ApiError&&err.status===409);setError(err instanceof Error?err.message:'Learning data unavailable.');}}).finally(()=>{if(active)setBusy(false);});return()=>{active=false;};},[client,user.id,revision]);
  const reload=()=>{setData(null);setBusy(true);setError('');setRevision(r=>r+1);};
  const d=data?.dashboard,h=data?.heatmap;
  return <main id="main" className="shell dash-main"><div className="dash-header"><div><span className="eyebrow">YOUR LEARNING WORKSPACE</span><h1>Welcome, {user.display_name}.</h1><p>Build consistency. Measure real improvement.</p></div><button className="button secondary" onClick={reload} disabled={busy}><RefreshCw size={16}/> Refresh</button></div>
    {busy?<div className="dash-loading" role="status"><span className="auth-spinner"/> Loading your learning activity…<div className="dash-skeleton" aria-hidden="true"/></div>:error?<section className="dash-panel" role="alert"><h2>{strict?'Progress paused during strict practice':'Learning data unavailable'}</h2><p>{strict?'Complete or abandon the active strict session before viewing analytics.':error}</p><button className="button secondary" onClick={reload}>Try again</button></section>:d&&h?<>
    <div className="dash-metrics">{[{icon:CheckCircle,label:'Problems solved',value:format(d.summary.unique_accepted_questions),note:'Unique accepted · 30 days'},{icon:Target,label:'Acceptance rate',value:d.summary.acceptance_rate===null?'—':`${d.summary.acceptance_rate.toFixed(1)}%`,note:d.summary.graded_attempts?`${format(d.summary.graded_attempts)} graded attempts · 30 days`:'No graded attempts yet'},{icon:Flame,label:'Current streak',value:`${h.summary.current_streak} days`,note:'UTC · 365-day window'},{icon:Activity,label:'Active days',value:format(h.summary.active_days),note:'Last 365 days'}].map(({icon:Icon,label,value,note})=><section className="dash-metric" key={label}><div><span>{label}</span><Icon size={19}/></div><strong>{value}</strong><small>{note}</small></section>)}</div>
    <div className="dash-actions"><div><span className="dash-kicker">QUICK ACTION</span><h2>Keep learning.</h2><p>Choose a challenge, ask the mentor or adjust your preferences.</p></div><div className="dash-action-links"><a className="button primary" href="/app/practice">Practice arena</a><a className="button secondary" href="/app/mentor">AI mentor</a><a className="button secondary" href="/app/github">GitHub integration</a><a className="button secondary" href="/app/settings"><Settings size={17}/> Learning preferences</a></div></div>
    <HeatmapCard data={h}/><div className="dash-lower"><section className="dash-panel"><div className="dash-panel-head"><div><span className="dash-kicker">PRACTICE</span><h2>Recent activity</h2><p>Daily totals · Most recent active days · UTC</p></div></div>{h.daily.filter(x=>x.activity_count>0).length===0?<p className="dash-empty">No completed practice attempts or reviews yet. Your first graded attempt or completed review will appear here.</p>:<div className="dash-recent">{h.daily.filter(x=>x.activity_count>0).slice(-5).reverse().map(x=><div key={x.day}><strong>{x.day}</strong><span>{format(x.attempts)} attempts · {format(x.accepted)} accepted · {format(x.reviews)} reviews</span></div>)}</div>}</section>
    <section className="dash-panel"><div className="dash-panel-head"><div><span className="dash-kicker">PERFORMANCE</span><h2>Practice snapshot</h2><p>Last 30 days · All supported languages</p></div></div><dl className="dash-facts"><div><dt>Independent attempts</dt><dd>{format(d.summary.independent_attempts)}</dd></div><div><dt>Guided attempts</dt><dd>{format(d.summary.guided_attempts)}</dd></div><div><dt>Completed reviews</dt><dd>{format(d.reviews.completed)}</dd></div></dl><p className="dash-note"><a href="/app/progress" className="button secondary">View progress analytics</a></p></section></div>
    </>:null}<p className="dash-note">Activity counts graded managed practice attempts and completed code reviews once each. Login and refresh do not count. Practice and code reviews update these counts after completion.</p></main>;
}
