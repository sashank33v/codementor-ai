#!/usr/bin/env python3
"""Actual local browser navigation, registration, profile, session and fail-closed UI checks."""
import json, os, re, secrets, shutil, sys
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

base, report = sys.argv[1:]
assert re.fullmatch(r'http://127\.0\.0\.1:[0-9]{1,5}',base)
report=Path(report); checks=[]; errors=[]; csp=[]
def passed(name):
    checks.append(name); print('PASS:',name,flush=True)
with sync_playwright() as p:
    args={'headless':True}
    if not Path(p.chromium.executable_path).is_file():
        exe=next((shutil.which(n) for n in ('chromium','chromium-browser','google-chrome') if shutil.which(n)),None)
        if exe: args['executable_path']=exe
    browser=p.chromium.launch(**args)
    try:
        context=browser.new_context(viewport={'width':1366,'height':900})
        context.route('**/*',lambda route: route.continue_() if route.request.url.startswith(base+'/') or route.request.url.startswith(('data:','blob:')) else route.abort())
        page=context.new_page(); page.set_default_timeout(18000)
        page.on('pageerror',lambda err:errors.append(str(err)[:300]))
        page.on('console',lambda msg:csp.append(msg.text[:300]) if msg.type=='error' and ('Content Security Policy' in msg.text or 'violates the following' in msg.text) else None)
        page.goto(base+'/app/editor'); page.wait_for_url(base+'/login'); expect(page.locator('form.auth-form')).to_be_visible(); passed('anonymous protected route redirects to login')
        page.goto(base+'/register'); expect(page.locator('input[name=display_name]')).to_be_visible()
        email='f13-final-'+secrets.token_hex(8)+'@codementor.local'; password=secrets.token_urlsafe(28)
        page.locator('input[name=display_name]').fill('Final Browser Test'); page.locator('input[name=email]').fill(email); page.locator('input[name=password]').fill(password); page.locator('input[name=confirmation]').fill(password)
        with page.expect_response(lambda r:r.url==base+'/api/v1/auth/register' and r.request.method=='POST') as event: page.locator('form.auth-form button[type=submit]').click()
        assert event.value.status==201, 'Registration API failed'; page.wait_for_url(base+'/login'); passed('real browser registration')
        page.locator('input[name=email]').fill(email); page.locator('input[name=password]').fill(password)
        with page.expect_response(lambda r:r.url==base+'/api/v1/auth/login' and r.request.method=='POST') as event: page.locator('form.auth-form button[type=submit]').click()
        assert event.value.status==200, 'Login API failed'; page.wait_for_url(base+'/app'); expect(page.get_by_role('heading',name='Welcome, Final Browser Test.')).to_be_visible(); expect(page.get_by_role('heading',name='Learning activity')).to_be_visible(timeout=30000); passed('real browser login and learning dashboard')
        page.reload(); expect(page.get_by_role('heading',name='Welcome, Final Browser Test.')).to_be_visible(); passed('session restoration after reload')
        page.goto(base+'/app/settings'); expect(page.get_by_role('heading',name='Settings',exact=True)).to_be_visible(); page.get_by_label('Display name',exact=True).fill('Final Updated Profile'); page.get_by_role('button',name='Save profile').click(); expect(page.get_by_text('Profile saved.',exact=True)).to_be_visible(); passed('profile update')
        for route in ('editor','review','practice','mentor','progress','github'):
            page.goto(base+'/app/'+route); expect(page.locator('nav[aria-label="Application navigation"]')).to_be_visible(); expect(page.locator('main h1').first).to_be_visible(timeout=30000)
            assert page.url==base+'/app/'+route and page.locator('main h1').first.inner_text()!='Page not found', 'Protected feature route missing: '+route
            passed('browser route renders: '+route)
        page.goto(base+'/app/editor'); expect(page.get_by_role('heading',name='Code playground')).to_be_visible(); page.get_by_role('button',name='Run code').click(); expect(page.get_by_text('Execution service unavailable. Try again when the service is ready.',exact=True)).to_be_visible(timeout=30000); passed('disabled executor fails closed in browser')
        page.goto(base+'/app'); expect(page.get_by_role('heading',name='Welcome, Final Updated Profile.')).to_be_visible(); passed('saved profile survives navigation')
        # Use an isolated tab, no real credentials or external integrations.
        page.get_by_role('button',name=re.compile(r'Sign out|Log out',re.I)).click(); page.wait_for_url(base+'/login'); page.goto(base+'/app'); page.wait_for_url(base+'/login'); passed('logout and protected navigation')
        assert not errors and not csp, 'Uncaught browser error or CSP violation'
        passed('no uncaught JS errors or observed CSP violations')
        (report/'browser.json').write_text(json.dumps({'status':'PASS','checks':checks,'scope':'local browser; external AI/GitHub/executor disabled','page_errors':errors,'csp_errors':csp},indent=2)+'\n')
    finally:
        if not (report/'browser.json').exists(): (report/'browser.json').write_text(json.dumps({'status':'FAIL','checks':checks,'page_errors':errors,'csp_errors':csp},indent=2)+'\n')
        browser.close()
