const isLanguage=(v:unknown):v is RunLanguage=>v==='python'||v==='go'||v==='javascript';
const validText=(v:unknown,max:number):v is string=>typeof v==='string'&&!v.includes('\0')&&new TextEncoder().encode(v).length<=max;
import type {RunLanguage} from './editor';
export const REVIEW_LIMIT=10000, CASE_LIMIT=2048;
export type ReviewCase={stdin:string;expected_stdout:string};
export type ReviewInput={language:RunLanguage;source_code:string;explanation_language:'english'|'telgish';consent_external_ai:boolean;cloud_execution_consent?:boolean;verify_fix:boolean;verification_cases:ReviewCase[]};
export const CATEGORIES=['bug','security','performance','readability','maintainability','complexity','best_practice'] as const;
export const SEVERITIES=['critical','high','medium','low','info'] as const;
export type Finding={id:string;category:typeof CATEGORIES[number];severity:typeof SEVERITIES[number];title:string;description:string;recommendation:string;start_line:number|null;end_line:number|null};
export type Citation={id:string;finding_id:string;title:string;heading:string|null;document_url:string|null;quoted_excerpt:string};
export type Verification={status:'passed'|'failed'|'unavailable'|'unverified';tests_total:number;tests_passed:number;baseline_passed:number;baseline_tested:number;fix_tested:number;reason:string;executor?:'onlinecompiler'};
export type Suggestion={id:string;suggested_code:string;explanation:string;verification_status:Verification['status'];tests_total:number;tests_passed:number;verification_details:Verification};
export type ReviewListItem={id:string;language:RunLanguage;status:string;summary:string|null;quality_score:number|null;created_at:string};
export type Review=ReviewListItem&{source_code:string;time_complexity:string|null;space_complexity:string|null;ai_provider:string|null;ai_model:string|null;error_message:string|null;findings:Finding[];suggestions:Suggestion[];citations:Citation[];review_metadata:Record<string,unknown>};
export const isID=(x:unknown):x is string=>typeof x==='string'&&/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(x);
const obj=(x:unknown):x is Record<string,unknown>=>!!x&&typeof x==='object'&&!Array.isArray(x);
const str=(x:unknown):x is string=>typeof x==='string';
const score=(x:unknown)=>x===null||(typeof x==='number'&&Number.isFinite(x)&&x>=0&&x<=100);
const count=(x:unknown):x is number=>typeof x==='number'&&Number.isInteger(x)&&x>=0&&x<=2;
const check=(ok:unknown)=>{if(!ok)throw new Error('Invalid review response. Reload review history.');};
export function validateReviewInput(r:ReviewInput){
 if(!isLanguage(r.language)||!['english','telgish'].includes(r.explanation_language))return 'Choose a supported language.';
 if(!validText(r.source_code,REVIEW_LIMIT)||!r.source_code.trim())return 'Enter source code of 1–10,000 UTF-8 bytes without NUL characters.';
 if(r.cloud_execution_consent&&!r.verify_fix)return 'External execution consent requires verification cases.';
 if(!r.consent_external_ai)return 'Consent is required before sending source code to external AI.';
 if(r.verification_cases.length>2||r.verify_fix!==(r.verification_cases.length>0)||r.verification_cases.some(c=>!validText(c.stdin,CASE_LIMIT)||!validText(c.expected_stdout,CASE_LIMIT)))return 'Provide 1–2 verification cases, each input and expected output at most 2,048 UTF-8 bytes.';
 return '';
}
export function parseListItem(raw:unknown):ReviewListItem{
 check(obj(raw));const r=raw as ReviewListItem;
 check(isID(r.id)&&isLanguage(r.language)&&['queued','pending','running','completed','failed'].includes(r.status)&&(r.summary===null||str(r.summary))&&score(r.quality_score)&&str(r.created_at)&&Number.isFinite(Date.parse(r.created_at)));
 return r;
}
export function parseHistory(raw:unknown):ReviewListItem[]{check(obj(raw)&&Array.isArray(raw.reviews)&&raw.reviews.length<=50);return (raw as {reviews:unknown[]}).reviews.map(parseListItem);}
export function parseReview(raw:unknown,expectedID?:string):Review{
 const r=raw as Review;parseListItem(raw);
 check((!expectedID||r.id===expectedID)&&validText(r.source_code,REVIEW_LIMIT)&&r.source_code.trim()&&Array.isArray(r.findings)&&r.findings.length<=8&&Array.isArray(r.suggestions)&&r.suggestions.length<=1&&Array.isArray(r.citations)&&r.citations.length<=24&&obj(r.review_metadata));
 check([r.time_complexity,r.space_complexity,r.ai_provider,r.ai_model,r.error_message].every(x=>x===null||str(x)));
 if(r.status==='completed')check(str(r.summary)&&!!r.summary&&r.quality_score!==null&&str(r.time_complexity)&&str(r.space_complexity));
 const lines=r.source_code.split('\n').length;
 const line=(x:unknown)=>typeof x==='number'&&Number.isInteger(x)&&x>=1&&x<=lines;
 for(const f of r.findings)check(obj(f)&&isID(f.id)&&CATEGORIES.includes(f.category)&&SEVERITIES.includes(f.severity)&&str(f.title)&&str(f.description)&&str(f.recommendation)&&(f.start_line===null||line(f.start_line))&&(f.end_line===null||(f.start_line!==null&&line(f.end_line)&&f.end_line>=f.start_line)));
 for(const c of r.citations)check(obj(c)&&isID(c.id)&&r.findings.some(f=>f.id===c.finding_id)&&str(c.title)&&str(c.quoted_excerpt)&&(c.heading===null||str(c.heading))&&(c.document_url===null||str(c.document_url)));
 for(const s of r.suggestions){check(obj(s)&&isID(s.id)&&validText(s.suggested_code,REVIEW_LIMIT)&&s.suggested_code.trim()&&s.suggested_code.trim()!==r.source_code.trim()&&str(s.explanation)&&obj(s.verification_details));const v=s.verification_details;check(['passed','failed','unavailable','unverified'].includes(v.status)&&s.verification_status===v.status&&count(v.tests_total)&&count(v.tests_passed)&&count(v.baseline_tested)&&count(v.baseline_passed)&&count(v.fix_tested)&&v.tests_passed<=v.fix_tested&&v.fix_tested<=v.tests_total&&v.baseline_passed<=v.baseline_tested&&v.baseline_tested<=v.tests_total&&s.tests_total===v.tests_total&&s.tests_passed===v.tests_passed&&str(v.reason)&&(v.executor===undefined||v.executor==='onlinecompiler'));if(v.status==='passed')check(v.tests_total>0&&v.tests_passed===v.tests_total&&v.fix_tested===v.tests_total&&v.baseline_tested===v.tests_total);if(v.status==='failed')check(v.tests_total>0&&v.tests_passed<v.tests_total&&v.fix_tested===v.tests_total&&v.baseline_tested===v.tests_total);}
 return r;
}
export function safeCitationURL(x:unknown):string|undefined{if(!str(x))return;try{const u=new URL(x);if(u.protocol==='https:'&&!u.username&&!u.password)return u.href;}catch{/* plain text only */}}
export type DiffRow={kind:'same'|'remove'|'add';text:string;oldLine:number|null;newLine:number|null};
// Exact line LCS under a fixed memory bound. Large inputs use a correct full replacement diff.
export function diffLines(before:string,after:string):DiffRow[]{const a=before.split('\n'),b=after.split('\n'),out:DiffRow[]=[];let i=0,j=0;const emit=(kind:DiffRow['kind'])=>{if(kind==='same'){out.push({kind,text:a[i],oldLine:++i,newLine:++j});}else if(kind==='remove'){out.push({kind,text:a[i],oldLine:++i,newLine:null});}else out.push({kind,text:b[j],oldLine:null,newLine:++j});};
 if((a.length+1)*(b.length+1)>250000){while(i<a.length)emit('remove');while(j<b.length)emit('add');return out;}
 const w=b.length+1,dp=new Uint32Array((a.length+1)*w);for(let x=a.length-1;x>=0;x--)for(let y=b.length-1;y>=0;y--)dp[x*w+y]=a[x]===b[y]?1+dp[(x+1)*w+y+1]:Math.max(dp[(x+1)*w+y],dp[x*w+y+1]);
 while(i<a.length||j<b.length){if(i<a.length&&j<b.length&&a[i]===b[j])emit('same');else if(j===b.length||(i<a.length&&dp[(i+1)*w+j]>=dp[i*w+j+1]))emit('remove');else emit('add');}return out;
}
