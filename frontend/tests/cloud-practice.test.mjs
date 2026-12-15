import test from 'node:test';
import assert from 'node:assert/strict';
import {executionScope,parseTopics,parseSession} from '../src/lib/practice.ts';
test('cloud practice capability defaults private and rejects unknown values',()=>{
  assert.equal(parseTopics({topics:[],generation_available:true}).cloudPractice,false);
  assert.equal(parseTopics({topics:[],generation_available:true,cloud_practice:true}).cloudPractice,true);
  assert.throws(()=>parseTopics({topics:[],generation_available:true,cloud_practice:'true'}));
  assert.equal(executionScope(undefined),'private');assert.equal(executionScope('cloud_learning'),'cloud_learning');assert.throws(()=>executionScope('unknown'));
});
test('cloud historical sessions cannot masquerade as strict sessions',()=>{
 const s={id:'12345678-1234-1234-1234-123456789abc',question_id:'12345678-1234-1234-1234-123456789abd',title:'Cloud sample',language:'python',mode:'guided',status:'active',started_at:'2026-12-15T00:00:00Z',server_now:'2026-12-15T00:00:00Z',expires_at:null,remaining_seconds:null,hints_used:0,submission:null,execution_scope:'cloud_learning'};
 assert.equal(parseSession(s).execution_scope,'cloud_learning');
 assert.throws(()=>parseSession({...s,mode:'strict',expires_at:'2026-12-15T00:05:00Z',remaining_seconds:300}));
});
