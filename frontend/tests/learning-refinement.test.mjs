import test from 'node:test';
import assert from 'node:assert/strict';
import {inlineParts,answerBlocks,acceptedQuestions,filterLibrary} from '../src/lib/learning-refinement.ts';
test('mentor renders supported inline syntax without HTML interpretation',()=>{
 assert.deepEqual(inlineParts('Use **modulo** and `x % 2`. <img onerror=x>'),[{kind:'text',text:'Use '},{kind:'strong',text:'modulo'},{kind:'text',text:' and '},{kind:'code',text:'x % 2'},{kind:'text',text:'. <img onerror=x>'}]);
 assert.deepEqual(inlineParts('`**code**`'),[{kind:'code',text:'**code**'}]);
});
test('fenced code preserves newlines and does not become inline markup',()=>{
 assert.deepEqual(answerBlocks('Before\n```python\nprint("**x**")\n  x=2\n```\nAfter'),[{kind:'text',text:'Before'},{kind:'code',language:'python',text:'print("**x**")\n  x=2'},{kind:'text',text:'After'}]);
});
test('unclosed fences and HTML stay literal',()=>{
 const text='hello\n```js\n<script>alert(1)</script>';assert.deepEqual(answerBlocks(text),[{kind:'text',text}]);
 assert.deepEqual(inlineParts('[click](javascript:alert(1))'),[{kind:'text',text:'[click](javascript:alert(1))'}]);
});
test('library completion is based only on completed accepted submissions',()=>{
 const rows=[{id:'a',title:'Sum multiples',language:'python',topic:'sum_multiples',difficulty:'easy'},{id:'b',title:'Window maximum',language:'go',topic:'window_max',difficulty:'medium'}];
 const solved=acceptedQuestions([{question_id:'a',submission:{status:'completed',verdict:'accepted'}},{question_id:'b',submission:{status:'running',verdict:'accepted'}},{question_id:'b',submission:{status:'completed',verdict:'wrong_answer'}}]);
 assert.deepEqual([...solved],['a']);assert.deepEqual(filterLibrary(rows,solved,'sum multiples','python','easy','solved'),[rows[0]]);assert.deepEqual(filterLibrary(rows,solved,'','all','all','unsolved'),[rows[1]]);assert.deepEqual(filterLibrary(rows,solved,'','go','easy','all'),[]);
});
