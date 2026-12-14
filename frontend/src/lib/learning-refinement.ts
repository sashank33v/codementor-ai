// Deliberately small Markdown subset. All values are rendered as React text, never HTML.
export type InlinePart={kind:'text'|'code'|'strong';text:string};
export type AnswerBlock={kind:'text'|'code';text:string;language?:string};
export function inlineParts(value:string):InlinePart[]{
 const out:InlinePart[]=[]; const re=/`([^`\n]+)`|\*\*([^*\n]+)\*\*/g; let at=0;
 for(const m of value.matchAll(re)){const i=m.index!;if(i>at)out.push({kind:'text',text:value.slice(at,i)});out.push({kind:m[1]!==undefined?'code':'strong',text:m[1]??m[2]});at=i+m[0].length;}
 if(at<value.length)out.push({kind:'text',text:value.slice(at)});return out;
}
export function answerBlocks(value:string):AnswerBlock[]{
 const lines=value.replace(/\r\n/g,'\n').split('\n');const out:AnswerBlock[]=[];let plain:string[]=[];
 function flush(){if(plain.length){out.push({kind:'text',text:plain.join('\n')});plain=[];}}
 for(let i=0;i<lines.length;i++){
   const open=/^ {0,3}```([a-zA-Z0-9_+-]{0,24})[ \t]*$/.exec(lines[i]);
   if(!open){plain.push(lines[i]);continue;}
   let end=i+1;while(end<lines.length&&!/^ {0,3}```[ \t]*$/.test(lines[end]))end++;
   if(end===lines.length){plain.push(...lines.slice(i));break;}
   flush();out.push({kind:'code',language:open[1]||undefined,text:lines.slice(i+1,end).join('\n')});i=end;
 }
 flush();return out;
}
export type LibraryRow={id:string;title:string;language:string;topic:string;difficulty:string};
export type LibrarySession={question_id:string;submission:{status:string;verdict:string|null}|null};
export function acceptedQuestions(sessions:readonly LibrarySession[]):Set<string>{return new Set(sessions.filter(s=>s.submission?.status==='completed'&&s.submission.verdict==='accepted').map(s=>s.question_id));}
export function filterLibrary<T extends LibraryRow>(rows:readonly T[],solved:ReadonlySet<string>,search:string,language:string,difficulty:string,status:string):T[]{
 const q=search.trim().toLowerCase();return rows.filter(r=>(language==='all'||r.language===language)&&(difficulty==='all'||r.difficulty===difficulty)&&(status==='all'||(status==='solved'?solved.has(r.id):status==='unsolved'&&!solved.has(r.id)))&&(!q||`${r.title} ${r.topic.replaceAll('_',' ')} ${r.language}`.toLowerCase().includes(q)));
}
