import { Component, lazy, Suspense, useEffect, useState } from 'react';
import type { ReactNode } from 'react';
import { DEFAULT_SETTINGS } from './lib/editor';
import type { EditorSettings, RunLanguage } from './lib/editor';
import type { Theme } from './lib/preferences';
const MonacoPane=lazy(()=>import('./monaco-pane'));
class Boundary extends Component<{children:ReactNode;fallback:ReactNode},{failed:boolean}>{state={failed:false};static getDerivedStateFromError(){return {failed:true};}render(){return this.state.failed?this.props.fallback:this.props.children;}}
export function useNarrowEditor(){const [n,setN]=useState(()=>matchMedia('(max-width: 760px)').matches);useEffect(()=>{const m=matchMedia('(max-width: 760px)');const change=()=>setN(m.matches);m.addEventListener('change',change);change();return()=>m.removeEventListener('change',change);},[]);return n;}
export function SharedCode({code,language,theme,settings=DEFAULT_SETTINGS,disabled=false,onChange,onRun,label='Source code'}:{code:string;language:RunLanguage;theme:Theme;settings?:EditorSettings;disabled?:boolean;onChange:(v:string)=>void;onRun?:()=>void;label?:string}){
 const narrow=useNarrowEditor(),[native,setNative]=useState(false);const plain=<textarea className="shared-native" aria-label={label} value={code} readOnly={disabled} onChange={e=>onChange(e.target.value)} spellCheck={false} autoCapitalize="off" autoCorrect="off" style={{fontSize:settings.fontSize,tabSize:settings.tabSize}}/>;
 return <div className="shared-editor"><div className="shared-editor-head"><span>{narrow||native?'Plain text editor':'Monaco editor'}</span>{!narrow&&<button type="button" className="button secondary" onClick={()=>setNative(n=>!n)}>Use {native?'Monaco':'plain text'}</button>}</div><div className="shared-editor-body">{narrow||native?plain:<Boundary fallback={plain}><Suspense fallback={<p role="status">Loading editor…</p>}><MonacoPane code={code} language={language} settings={settings} theme={theme} readOnly={disabled} onChange={onChange} onRun={()=>{if(!disabled)onRun?.();}} onReady={()=>{}} onError={()=>setNative(true)}/></Suspense></Boundary>}</div></div>;
}
