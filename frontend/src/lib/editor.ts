export const LANGUAGES = ['python','go','javascript'] as const;
export type RunLanguage = typeof LANGUAGES[number];
export const LANGUAGE_NAMES: Record<RunLanguage,string> = {python:'Python',go:'Go',javascript:'JavaScript'};
export const STARTERS: Record<RunLanguage,string> = {
  python: 'print("Hello, CodeMentor!")\n',
  go: 'package main\n\nimport "fmt"\n\nfunc main() {\n  fmt.Println("Hello, CodeMentor!")\n}\n',
  javascript: 'console.log("Hello, CodeMentor!");\n',
};
export type EditorSettings = {fontSize:number;tabSize:number;lineNumbers:boolean;minimap:boolean;wordWrap:boolean;autoClosingBrackets:boolean};
export const DEFAULT_SETTINGS: Readonly<EditorSettings> = Object.freeze({fontSize:16,tabSize:2,lineNumbers:true,minimap:true,wordWrap:true,autoClosingBrackets:true});
export const SOURCE_LIMIT=65536, STDIN_LIMIT=16384;
export function bytes(s:string){return new TextEncoder().encode(s).length;}
export function isLanguage(v:unknown):v is RunLanguage{return typeof v==='string'&&(LANGUAGES as readonly string[]).includes(v);}
export function validText(value:unknown,max:number):value is string{return typeof value==='string'&&!value.includes('\0')&&bytes(value)<=max;}
export function validateRun(language:unknown,code:unknown,stdin:unknown):string{
  if(!isLanguage(language))return 'Choose an executable language.';
  if(!validText(code,SOURCE_LIMIT)||!code.trim())return 'Enter source code of 1–65,536 UTF-8 bytes without NUL characters.';
  if(!validText(stdin,STDIN_LIMIT))return 'Input must be at most 16,384 UTF-8 bytes without NUL characters.';
  return '';
}
export type Draft={language:RunLanguage;code:Record<RunLanguage,string>;stdin:Record<RunLanguage,string>;settings:EditorSettings};
export function freshDraft():Draft{return {language:'python',code:{...STARTERS},stdin:{python:'',go:'',javascript:''},settings:{...DEFAULT_SETTINGS}};}
export function readDraft(raw:unknown):Draft{
  const d=freshDraft();
  try{
    if(typeof raw!=='string'||raw.length>600000)return d;
    const v=JSON.parse(raw);if(!v||typeof v!=='object'||Array.isArray(v))return d;
    if(isLanguage(v.language))d.language=v.language;
    for(const l of LANGUAGES){if(validText(v.code?.[l],SOURCE_LIMIT))d.code[l]=v.code[l];if(validText(v.stdin?.[l],STDIN_LIMIT))d.stdin[l]=v.stdin[l];}
    const s=v.settings;if(s&&typeof s==='object'){
      if(Number.isInteger(s.fontSize)&&s.fontSize>=12&&s.fontSize<=24)d.settings.fontSize=s.fontSize;
      if(s.tabSize===2||s.tabSize===4)d.settings.tabSize=s.tabSize;
      for(const k of ['lineNumbers','minimap','wordWrap','autoClosingBrackets'] as const)if(typeof s[k]==='boolean')d.settings[k]=s[k];
    }
  }catch{/* corrupt local storage: use safe defaults */}
  return d;
}
export const VERDICTS=['success','compilation_error','runtime_error','time_limit_exceeded','memory_limit_exceeded','output_limit_exceeded'] as const;
export type RunResult={language:RunLanguage;version:string;verdict:typeof VERDICTS[number];stdout:string;stderr:string;exit_code:number|null;signal:string|null;runtime_ms:number|null;memory_kb:number|null;stage:'compile'|'run';engine_status?:string};
export function parseResult(value:unknown,language:RunLanguage):RunResult{
  if(!value||typeof value!=='object')throw new Error('Invalid execution response.');
  const r=value as RunResult;
  const nullableInt=(x:unknown,nonnegative=false)=>x===null||(typeof x==='number'&&Number.isSafeInteger(x)&&(!nonnegative||x>=0));
  if(r.language!==language||typeof r.version!=='string'||!r.version||!(VERDICTS as readonly string[]).includes(r.verdict)||typeof r.stdout!=='string'||typeof r.stderr!=='string'||bytes(r.stdout)>16384||bytes(r.stderr)>16384||!nullableInt(r.exit_code)||!(r.signal===null||typeof r.signal==='string')||!nullableInt(r.runtime_ms,true)||!nullableInt(r.memory_kb,true)||!['compile','run'].includes(r.stage))throw new Error('Invalid execution response.');
  if(r.verdict==='success'&&(r.stage!=='run'||r.exit_code!==0||r.signal!==null))throw new Error('Inconsistent execution response.');
  return r;
}
export function draftKey(userId:string){return 'codementor.editor.v1.'+userId;}
export function verdictLabel(v:RunResult['verdict']){return ({success:'Execution completed',compilation_error:'Compilation error',runtime_error:'Runtime error',time_limit_exceeded:'Time limit exceeded',memory_limit_exceeded:'Memory limit exceeded',output_limit_exceeded:'Output limit exceeded'})[v];}
