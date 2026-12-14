export function initialPracticeTab(status:'active'|'submitted'|'abandoned'|'expired'):'code'|'results'{return status==='active'?'code':'results';}
export function resultMetrics(v:{status:string;passed:number;total:number;runtime_ms:number|null;memory_kb:number|null}){
 return [{label:'Tests passed',value:v.status==='completed'?`${v.passed} / ${v.total}`:'Not assessed'},{label:'Runtime',value:v.runtime_ms===null?'Unavailable':`${v.runtime_ms} ms`},{label:'Memory',value:v.memory_kb===null?'Unavailable':`${v.memory_kb} KiB`}];
}
