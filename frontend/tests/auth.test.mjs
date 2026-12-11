import test from 'node:test';
import assert from 'node:assert/strict';
import { AuthClient, ApiError, REFRESH_KEY, validateRegistration } from '../src/lib/auth.ts';
const user={id:'user-1',display_name:'Test User',email:'test@example.com',created_at:'2026-12-11T00:00:00Z'};
const pair=(n)=>({access_token:`access-${n}`,refresh_token:String(n).repeat(43),token_type:'Bearer',expires_in:900});
const json=(data,status=200,headers={})=>new Response(JSON.stringify(data),{status,headers:{'Content-Type':'application/json',...headers}});
function storage(initial={}){const data=new Map(Object.entries(initial));return {getItem:k=>data.get(k)??null,setItem:(k,v)=>data.set(k,v),removeItem:k=>data.delete(k)};}
function mock(handler,s=storage()){const calls=[];const client=new AuthClient(async(url,init)=>{const c={url,method:init.method,body:init.body?JSON.parse(init.body):null,auth:init.headers.Authorization};calls.push(c);return handler(c);},s);return {client,calls,s};}
test('registration matches F2 password and display name constraints',()=>{
  assert.equal(validateRegistration(' Test ','test@example.com','a'.repeat(15),'a'.repeat(15)),'');
  assert.match(validateRegistration('Test','test@example.com','short','short'),/15/);
  assert.match(validateRegistration('Test','test@example.com','a'.repeat(15),'b'.repeat(15)),/match/);
  assert.match(validateRegistration(' ','test@example.com','a'.repeat(15),'a'.repeat(15)),/display/);
  assert.match(validateRegistration('Test','bad-email','a'.repeat(15),'a'.repeat(15)),/email/);
});
test('register then login stores only the rotating refresh token',async()=>{
 const {client,calls,s}=mock(c=>c.url.endsWith('/register')?json({user},201):json({...pair(1),user}));
 await client.restore();assert.equal(client.snapshot().status,'anonymous');
 await client.register(' Test User ',' TEST@example.com ','secret phrase 123');
 assert.deepEqual(calls[0].body,{display_name:'Test User',email:'test@example.com',password:'secret phrase 123'});
 assert.equal(client.snapshot().status,'anonymous');
 await client.signIn('test@example.com','secret phrase 123');
 assert.equal(client.snapshot().user.id,user.id);assert.equal(s.getItem(REFRESH_KEY),pair(1).refresh_token);assert.equal(s.getItem('access_token'),null);
});
test('restoration is single-flight even when called twice',async()=>{
 const {client,calls,s}=mock(c=>c.url.endsWith('/refresh')?json(pair(2)):json({user}),storage({[REFRESH_KEY]:pair(1).refresh_token}));
 await Promise.all([client.restore(),client.restore()]);assert.equal(client.snapshot().status,'authenticated');assert.equal(calls.filter(c=>c.url.endsWith('/refresh')).length,1);assert.equal(calls[1].auth,'Bearer access-2');assert.equal(s.getItem(REFRESH_KEY),pair(2).refresh_token);
});
test('concurrent expired requests cause only one refresh and retry each once',async()=>{
 let refreshCount=0;const {client,calls}=mock(async c=>{
   if(c.url.endsWith('/login'))return json({...pair(1),user});
   if(c.url.endsWith('/refresh')){refreshCount++;await new Promise(r=>setTimeout(r,10));return json(pair(2));}
   return c.auth==='Bearer access-1'?json({error:'authentication required'},401):json({ok:true});
 });await client.restore();await client.signIn(user.email,'secret phrase 123');
 assert.deepEqual(await Promise.all([client.request('/auth/me'),client.request('/users/me/preferences')]),[{ok:true},{ok:true}]);
 assert.equal(refreshCount,1);assert.equal(calls.filter(c=>c.auth==='Bearer access-2').length,2);
});
test('uncertain rotation fails closed without replay',async()=>{
 const {client,calls,s}=mock(c=>{if(c.url.endsWith('/refresh'))throw Error('network lost');return json({...pair(1),user});},storage({[REFRESH_KEY]:pair(1).refresh_token}));
 await client.restore();assert.equal(client.snapshot().status,'anonymous');assert.equal(s.getItem(REFRESH_KEY),null);assert.equal(calls.length,1);assert.match(client.snapshot().notice,/renewed/);
});
test('logout sends bearer token and clears tab credentials; failed revocation is explicit',async()=>{
 for(const fail of [false,true]){const {client,calls,s}=mock(c=>c.url.endsWith('/logout')?(fail?json({error:'logout unavailable'},503):new Response(null,{status:204})):json({...pair(1),user}));await client.restore();await client.signIn(user.email,'secret phrase 123');await client.signOut();assert.equal(calls.at(-1).auth,'Bearer access-1');assert.equal(client.snapshot().status,'anonymous');assert.equal(s.getItem(REFRESH_KEY),null);assert.match(client.snapshot().notice,fail?/could not be confirmed/:/Signed out\./);await assert.rejects(client.request('/auth/me'),e=>e instanceof ApiError&&e.status===401);}
});
test('invalid login, throttling and unauthorized direct access do not invent sessions',async()=>{
 const {client,calls}=mock(()=>json({error:'server busy'},429,{'Retry-After':'12'}));await client.restore();await assert.rejects(client.request('/auth/me'),/Sign in/);assert.equal(calls.length,0);await assert.rejects(client.signIn(user.email,'secret phrase 123'),/12 seconds/);assert.equal(client.snapshot().status,'anonymous');
});
test('reject external and traversal paths before sending authorization',async()=>{
 const {client,calls}=mock(()=>json({...pair(1),user}));await client.restore();await client.signIn(user.email,'secret phrase 123');for(const path of ['https://example.org','//evil.org','/../evil'])await assert.rejects(client.request(path),/Invalid API path/);assert.equal(calls.length,1);
});
test('profile patch uses backend response and preserves real identity',async()=>{
 const {client,calls}=mock(c=>c.url.endsWith('/login')?json({...pair(1),user}):json({user:{...user,display_name:'Updated'}}));await client.restore();await client.signIn(user.email,'secret phrase 123');await client.updateName(' Updated ');assert.deepEqual(calls.at(-1).body,{display_name:'Updated'});assert.equal(client.snapshot().user.display_name,'Updated');
});
test('invalid credentials remain anonymous and do not rotate',async()=>{
 const {client,calls,s}=mock(()=>json({error:'invalid email or password'},401));await client.restore();await assert.rejects(client.signIn(user.email,'incorrect password'),/invalid email or password/);assert.equal(client.snapshot().status,'anonymous');assert.equal(calls.length,1);assert.equal(s.getItem(REFRESH_KEY),null);
});
test('second unauthorized response clears session; no unbounded retry',async()=>{
 const {client,calls,s}=mock(c=>c.url.endsWith('/login')?json({...pair(1),user}):c.url.endsWith('/refresh')?json(pair(2)):json({error:'authentication required'},401));await client.restore();await client.signIn(user.email,'secret phrase 123');await assert.rejects(client.request('/auth/me'),/authentication required/);assert.equal(client.snapshot().status,'anonymous');assert.equal(s.getItem(REFRESH_KEY),null);assert.equal(calls.filter(c=>c.url.endsWith('/refresh')).length,1);assert.equal(calls.filter(c=>c.url.endsWith('/me')).length,2);
});

test('reject malformed email without rejecting the local testing domain',()=>{for(const email of ['a@@b','a..b@example.com','a@-example.com','a@example..com','a@example.com@evil.com'])assert.match(validateRegistration('Test',email,'a'.repeat(15),'a'.repeat(15)),/email/);assert.equal(validateRegistration('Test','sashank@codementor.local','a'.repeat(15),'a'.repeat(15)),'');});
test('progress, language and preference requests carry a bounded timeout signal',async()=>{const signals=[];const client=new AuthClient(async(url,init)=>{signals.push(init.signal);return url.endsWith('/login')?json({...pair(1),user}):json({ok:true});},storage());await client.restore();await client.signIn(user.email,'secret phrase 123');for(const path of ['/progress/heatmap','/progress/dashboard?days=30&language=all','/users/me/preferences','/languages'])await client.request(path);assert.equal(signals.length,5);assert.ok(signals.every(s=>s instanceof AbortSignal&&!s.aborted));});
