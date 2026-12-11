import { useEffect, useRef } from 'react';
import * as monaco from 'monaco-editor/esm/vs/editor/editor.api';
import 'monaco-editor/esm/vs/editor/editor.all.js';
import 'monaco-editor/esm/vs/basic-languages/python/python.contribution.js';
import 'monaco-editor/esm/vs/basic-languages/go/go.contribution.js';
import 'monaco-editor/esm/vs/basic-languages/javascript/javascript.contribution.js';
import 'monaco-editor/esm/vs/language/typescript/monaco.contribution.js';
import EditorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker';
import TypeScriptWorker from 'monaco-editor/esm/vs/language/typescript/ts.worker?worker';
import type { EditorSettings, RunLanguage } from './lib/editor';
import type { Theme } from './lib/preferences';

// Bundle workers locally. No CDN, eval of user code or external language service.
Object.assign(globalThis,{MonacoEnvironment:{getWorker(_id:string,label:string){return label==='javascript'||label==='typescript'?new TypeScriptWorker():new EditorWorker();}}});
monaco.editor.defineTheme('codementor-dark',{base:'vs-dark',inherit:true,rules:[],colors:{'editor.background':'#101113','editorLineNumber.foreground':'#8b8e95','editorLineNumber.activeForeground':'#d4d4d8','editorCursor.foreground':'#4ade80','editor.selectionBackground':'#21583a','editor.lineHighlightBackground':'#191b1e'}});
monaco.editor.defineTheme('codementor-light',{base:'vs',inherit:true,rules:[],colors:{'editor.background':'#ffffff','editorLineNumber.foreground':'#626b64','editorCursor.foreground':'#15803d','editor.selectionBackground':'#cae8d1','editor.lineHighlightBackground':'#f1f5f2'}});
type Props={readOnly?:boolean;code:string;language:RunLanguage;settings:EditorSettings;theme:Theme;onChange:(v:string)=>void;onRun:()=>void;onReady:()=>void;onError:()=>void};
function options(s:EditorSettings):monaco.editor.IEditorOptions{return {fontFamily:'JetBrains Mono, monospace',fontSize:s.fontSize,lineNumbers:s.lineNumbers?'on':'off',minimap:{enabled:s.minimap},wordWrap:s.wordWrap?'on':'off',autoClosingBrackets:s.autoClosingBrackets?'always':'never',automaticLayout:true,scrollBeyondLastLine:false,padding:{top:12,bottom:12},ariaLabel:'Code editor',accessibilitySupport:'auto',renderWhitespace:'selection',folding:true,quickSuggestions:true,tabCompletion:'on',fixedOverflowWidgets:true};}
export default function MonacoPane(props:Props){
  const host=useRef<HTMLDivElement>(null),instance=useRef<monaco.editor.IStandaloneCodeEditor|null>(null),model=useRef<monaco.editor.ITextModel|null>(null),current=useRef(props),syncing=useRef(false);
  current.current=props;
  useEffect(()=>{if(!host.current)return;let ed:monaco.editor.IStandaloneCodeEditor|undefined,m:monaco.editor.ITextModel|undefined,change:monaco.IDisposable|undefined,action:monaco.IDisposable|undefined;
    try{
      const p=current.current;m=monaco.editor.createModel(p.code,p.language);model.current=m;m.updateOptions({tabSize:p.settings.tabSize,insertSpaces:true});
      ed=monaco.editor.create(host.current,{...options(p.settings),model:m,readOnly:p.readOnly??false,theme:p.theme==='dark'?'codementor-dark':'codementor-light'});instance.current=ed;
      change=m.onDidChangeContent(()=>{if(!syncing.current&&model.current)current.current.onChange(model.current.getValue());});
      action=ed.addAction({id:'codementor-run',label:'Run code',keybindings:[monaco.KeyMod.CtrlCmd|monaco.KeyCode.Enter],run:()=>current.current.onRun()});
      p.onReady();
    }catch{current.current.onError();}
    return()=>{action?.dispose();change?.dispose();ed?.dispose();m?.dispose();instance.current=null;model.current=null;};
  },[]);
  useEffect(()=>{const m=model.current;if(!m)return;syncing.current=true;try{if(m.getLanguageId()!==props.language)monaco.editor.setModelLanguage(m,props.language);if(m.getValue()!==props.code)m.setValue(props.code);m.updateOptions({tabSize:props.settings.tabSize,insertSpaces:true});}finally{syncing.current=false;}},[props.code,props.language,props.settings.tabSize]);
  useEffect(()=>{instance.current?.updateOptions({...options(props.settings),readOnly:props.readOnly??false});monaco.editor.setTheme(props.theme==='dark'?'codementor-dark':'codementor-light');},[props.settings,props.theme,props.readOnly]);
  return <div ref={host} className="monaco-host" data-testid="monaco-host"/>;
}
