import {test} from 'node:test';
import assert from 'node:assert/strict';
import {onRequest} from '../functions/[[path]].js';
const base='https://demo.pages.dev';
const backend='https://codementor-backend-ip6k.onrender.com';
async function mock(fn, run) {
  const old=globalThis.fetch; globalThis.fetch=fn;
  try { await run(); } finally { globalThis.fetch=old; }
}
const call=(path,options)=>onRequest({request:new Request(base+path,options)});
const json=(obj,status=200,headers={})=>new Response(JSON.stringify(obj),{status,headers:{'content-type':'application/json',...headers}});
test('same origin path and query, only explicit headers forwarded, no redirect or cache',async()=>{
  await mock(async(url,opts)=>{
    assert.equal(url,backend+'/api/v1/progress/dashboard?days=30&language=all');
    assert.equal(opts.headers.get('authorization'),'Bearer sample');
    assert.equal(opts.headers.get('cookie'),null);
    assert.equal(opts.headers.get('x-forwarded-for'),null);
    assert.equal(opts.redirect,'manual'); assert.equal(opts.cf.cacheTtl,0);
    return json({ok:true},200,{'set-cookie':'test=bad'});
  },async()=>{
    const r=await call('/api/v1/progress/dashboard?days=30&language=all',{headers:{authorization:'Bearer sample',cookie:'secret','x-forwarded-for':'fake'}});
    assert.equal(r.status,200); assert.equal(r.headers.get('cache-control'),'no-store');
    assert.equal(r.headers.get('set-cookie'),null); assert.deepEqual(await r.json(),{ok:true});
  });
});
test('private, invalid and cross-origin requests blocked before fetch',async()=>{
  await mock(()=>{throw Error('unexpected fetch')},async()=>{
    for(const p of ['/internal/llm/status','/metrics','/api/v1/../internal','/api/v1/%2finternal','/api/v1//health','/api/v2/health']) assert.equal((await call(p)).status,404,p);
    assert.equal((await call('/api/v1/health',{headers:{origin:'https://other.test'}})).status,403);
    assert.equal((await call('/api/v1/health',{method:'OPTIONS'})).status,405);
  });
});
test('JSON POST body and status preserved',async()=>{
  await mock(async(url,opts)=>{assert.equal(url,backend+'/api/v1/auth/login');assert.equal(new TextDecoder().decode(opts.body),'{"example":true}');return json({error:'invalid'},401)},async()=>{
    const r=await call('/api/v1/auth/login',{method:'POST',headers:{'content-type':'application/json',origin:base},body:'{"example":true}'});assert.equal(r.status,401);assert.equal((await r.json()).error,'invalid');
  });
});
test('oversized and non-JSON requests rejected without upstream call',async()=>{
  await mock(()=>{throw Error('unexpected fetch')},async()=>{
    assert.equal((await call('/api/v1/auth/login',{method:'POST',headers:{'content-type':'application/json'},body:'x'.repeat(262145)})).status,413);
    assert.equal((await call('/api/v1/auth/login',{method:'POST',headers:{'content-type':'text/plain'},body:'x'})).status,415);
  });
});
test('upstream redirects and HTML not relayed',async()=>{
  await mock(()=>Response.redirect('https://other.test'),async()=>assert.equal((await call('/api/v1/health')).status,502));
  await mock(()=>new Response('<html>startup</html>',{status:503,headers:{'content-type':'text/html'}}),async()=>{const r=await call('/api/v1/health');assert.equal(r.status,503);assert.equal((await r.json()).error,'Backend returned a non-JSON response');});
  await mock(()=>{throw Error('network')},async()=>assert.equal((await call('/api/v1/health')).status,502));
});
test('empty logout and rate limit response',async()=>{
  await mock(()=>new Response(null,{status:204}),async()=>assert.equal((await call('/api/v1/auth/logout',{method:'POST'})).status,204));
  await mock(()=>json({error:'rate limited'},429,{'retry-after':'15'}),async()=>{const r=await call('/api/v1/health');assert.equal(r.status,429);assert.equal(r.headers.get('retry-after'),'15')});
});
