export type ActivityDay = {day:string; attempts:number; accepted:number; reviews:number; activity_count:number; level:number};
export type Heatmap = {window:{days:number;timezone:string;from:string;through:string};summary:{total_activity:number;active_days:number;graded_attempts:number;accepted_attempts:number;completed_reviews:number;current_streak:number;longest_streak:number};daily:ActivityDay[]};
export type Dashboard = {window:{days:number;language:string;timezone:string;as_of:string};summary:{graded_attempts:number;accepted_attempts:number;unique_accepted_questions:number;acceptance_rate:number|null;independent_attempts:number;guided_attempts:number};daily:{day:string;attempts:number;accepted:number}[];reviews:{completed:number};weak_topics:{language:string;topic:string;mastery_score:number}[]};
export type CalendarCell = ActivityDay|null;
const DAY=86400000;
export function utcDate(s:string):Date {
  const d=new Date(s+'T00:00:00Z');
  if(!/^\d{4}-\d{2}-\d{2}$/.test(s)||!Number.isFinite(d.getTime())||d.toISOString().slice(0,10)!==s)throw new Error('Invalid activity date.');
  return d;
}
export const count=(n:unknown):n is number=>typeof n==='number'&&Number.isSafeInteger(n)&&n>=0;
export function activityLevel(n:number){return n===0?0:n===1?1:n<=3?2:n<=6?3:4;}
export function calendarWeeks(data:Heatmap):CalendarCell[][] {
  if(data.window.days!==365||data.window.timezone!=='UTC'||data.daily.length!==365)throw new Error('Invalid activity window.');
  const first=utcDate(data.window.from),last=utcDate(data.window.through);
  if(last.getTime()-first.getTime()!==364*DAY)throw new Error('Invalid activity window.');
  const cells:CalendarCell[]=Array.from({length:first.getUTCDay()},()=>null);
  let total=0,active=0,attempts=0,accepted=0,reviews=0,run=0,longest=0,lastActive=-1;
  data.daily.forEach((d,i)=>{
    if(utcDate(d.day).getTime()!==first.getTime()+i*DAY||![d.attempts,d.accepted,d.reviews,d.activity_count,d.level].every(count)||d.accepted>d.attempts||d.activity_count!==d.attempts+d.reviews||d.level!==activityLevel(d.activity_count))throw new Error('Invalid daily activity.');
    total+=d.activity_count;attempts+=d.attempts;accepted+=d.accepted;reviews+=d.reviews;
    if(d.activity_count){active++;run++;lastActive=i;longest=Math.max(longest,run);}else run=0;
    cells.push(d);
  });
  let current=0;if(lastActive>=363){for(let i=lastActive;i>=0&&data.daily[i].activity_count>0;i--)current++;}
  const s=data.summary;
  if(s.total_activity!==total||s.active_days!==active||s.graded_attempts!==attempts||s.accepted_attempts!==accepted||s.completed_reviews!==reviews||s.longest_streak!==longest||s.current_streak!==current)throw new Error('Inconsistent activity totals.');
  while(cells.length%7)cells.push(null);
  return Array.from({length:cells.length/7},(_,i)=>cells.slice(i*7,i*7+7));
}
export function monthLabels(weeks:CalendarCell[][]):{column:number;label:string}[]{
  const labels:{column:number;label:string}[]=[];
  weeks.forEach((week,i)=>{const day=week.find(d=>d&&d.day.endsWith('-01'))??(i===0?week.find(Boolean):null);if(day)labels.push({column:i+1,label:utcDate(day.day).toLocaleString('en-US',{month:'short',timeZone:'UTC'})});});
  // First partial month can sit immediately beside the next month. Avoid overlapping labels.
  return labels.filter((label,i)=>i===labels.length-1||labels[i+1].column-label.column>=3);
}
export function validateDashboard(d:Dashboard):Dashboard {
  if(d.window.days!==30||d.window.language!=='all'||d.window.timezone!=='UTC'||d.daily.length!==30)throw new Error('Invalid dashboard window.');
  const s=d.summary;
  if(![s.graded_attempts,s.accepted_attempts,s.unique_accepted_questions,s.independent_attempts,s.guided_attempts,d.reviews.completed].every(count)||s.accepted_attempts>s.graded_attempts||s.unique_accepted_questions>s.accepted_attempts||s.independent_attempts+s.guided_attempts!==s.graded_attempts|| (s.acceptance_rate!==null&&(!Number.isFinite(s.acceptance_rate)||s.acceptance_rate<0||s.acceptance_rate>100))||(s.graded_attempts===0)!==(s.acceptance_rate===null))throw new Error('Invalid dashboard totals.');
  let attempts=0,accepted=0;const first=utcDate(d.daily[0].day).getTime();
  for(const [i,day] of d.daily.entries()){if(utcDate(day.day).getTime()!==first+i*DAY||!count(day.attempts)||!count(day.accepted)||day.accepted>day.attempts)throw new Error('Invalid practice trend.');attempts+=day.attempts;accepted+=day.accepted;}
  // PostgreSQL returns an RFC3339 timestamp with an explicit offset. The last trend day must match its UTC date.
  const stamp=d.window.as_of;
  if(typeof stamp!=='string'||!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/.test(stamp)||!Number.isFinite(Date.parse(stamp)))throw new Error('Invalid dashboard timestamp.');
  utcDate(stamp.slice(0,10));
  if(new Date(stamp).toISOString().slice(0,10)!==d.daily[29].day)throw new Error('Inconsistent dashboard date.');
  // Match PostgreSQL numeric ROUND(...,2), including half-up ties, without floating-point rounding ambiguity.
  if(attempts>0){const denominator=BigInt(attempts);const cents=(BigInt(accepted)*20000n+denominator)/(2n*denominator);if(s.acceptance_rate!==Number(cents)/100)throw new Error('Inconsistent acceptance rate.');}
  if(attempts!==s.graded_attempts||accepted!==s.accepted_attempts||!Array.isArray(d.weak_topics))throw new Error('Inconsistent dashboard totals.');
  return d;
}
export function activityLabel(d:ActivityDay){return `${d.day} UTC: ${d.activity_count} activities, ${d.attempts} attempts, ${d.accepted} accepted, ${d.reviews} reviews`;}
