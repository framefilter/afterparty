"""Weboberfläche in WebKit, Chromium und Firefox (Playwright).   python tests/browsers/mobile_test.py <demo-binär> <world.json>

Je Engine und Gerät: Start und jeder Bereich laden ohne Fehler in der Konsole, ohne waagrechtes Überlaufen; ein Hinweis
(popover) öffnet sich ganz im Fenster und schließt mit Esc und mit Tippen daneben; die Leiste unten ist bedienbar
(erreichbar, wechselt den Bereich, „Menü“ öffnet und schließt). Dazu: Hinweis bei zu altem Browser (eine Fähigkeit
weggenommen), die erste Einrichtung (Passwort zuletzt gespeichert). Eine Engine, die sich nicht starten lässt (Browser
nicht installiert), wird übersprungen und genannt. LF_SHOTS=<Ordner>: Bildschirmfotos (WebKit iPhone SE, Firefox).
"""
import json
import os
import socket
import subprocess
import sys
import time
import urllib.request

from playwright.sync_api import sync_playwright

SECTIONS = ['', 'listen', 'speaker', 'ha', 'network', 'system']
SHOTS = os.environ.get('LF_SHOTS', '')
fails = 0


def ok(cond, msg):
    global fails
    print(('ok     ' if cond else 'FEHLER ') + msg, flush=True)
    if not cond:
        fails += 1


def start_demo(binary, world):
    s = socket.socket()
    s.bind(('127.0.0.1', 0))
    port = s.getsockname()[1]
    s.close()
    env = dict(os.environ, DEMO_LANG='en')
    proc = subprocess.Popen([binary, '-demo', world, '-listen', f'127.0.0.1:{port}'], env=env,
                            stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, cwd=os.path.dirname(os.path.dirname(world)))
    base = f'http://127.0.0.1:{port}'
    for _ in range(100):
        try:
            urllib.request.urlopen(base + '/api/status', timeout=1)
            break
        except OSError:
            time.sleep(0.1)
    return proc, base


def devices(pw):
    d = pw.devices
    return [
        ('webkit', 'iPhone 13', d['iPhone 13']),
        ('webkit', 'iPhone SE', d['iPhone SE']),
        ('chromium', 'Pixel 7', d['Pixel 7']),
        ('firefox', '390 px', {'viewport': {'width': 390, 'height': 844}}),
        ('chromium', '320 px', {'viewport': {'width': 320, 'height': 640}, 'is_mobile': True, 'has_touch': True, 'device_scale_factor': 2}),
        ('webkit', '320 px', {'viewport': {'width': 320, 'height': 568}, 'is_mobile': True, 'has_touch': True, 'device_scale_factor': 2}),
    ]


def goto(page, base, route):
    page.goto(f'{base}/#/{route}')
    page.wait_for_selector('#view > *', timeout=10000)
    page.wait_for_timeout(700)


def check_popover(page, tag):
    btn = page.locator('#view button.info:visible').first
    if btn.count() == 0:
        return
    btn.scroll_into_view_if_needed()
    page.wait_for_timeout(150)
    btn.click()
    pid = btn.get_attribute('popovertarget')
    pop = page.locator('#' + pid)
    page.wait_for_timeout(150)
    is_open = pop.evaluate('p => p.matches(":popover-open")')
    box = pop.bounding_box() or {}
    vw = page.evaluate('innerWidth')
    vh = page.evaluate('innerHeight')
    inside = bool(box) and box['x'] >= 0 and box['y'] >= 0 and box['x'] + box['width'] <= vw + 0.5 and box['y'] + box['height'] <= vh + 0.5
    ok(is_open and inside, f'{tag}: Hinweis öffnet sich ganz im Fenster ({box})')
    page.keyboard.press('Escape')
    page.wait_for_timeout(100)
    ok(not pop.evaluate('p => p.matches(":popover-open")'), f'{tag}: Esc schließt den Hinweis')
    btn.click()
    page.wait_for_timeout(100)
    page.mouse.click(5, vh // 2)
    page.wait_for_timeout(150)
    ok(not pop.evaluate('p => p.matches(":popover-open")'), f'{tag}: Tippen daneben schließt den Hinweis')


def check_bottom_bar(page, tag):
    if not page.locator('#bnav').is_visible():
        return
    reach = page.evaluate('''() => [...document.querySelectorAll('#bnav a, #bnav button')].every(e => {
        const r = e.getBoundingClientRect(), t = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
        return r.height >= 44 && t && e.contains(t); })''')
    ok(reach, f'{tag}: Leiste unten erreichbar, Knöpfe mindestens 44 px hoch')
    page.locator('#bnav a', has_text='Listen').click()
    page.wait_for_timeout(500)
    ok(page.evaluate('location.hash').startswith('#/listen'), f'{tag}: Leiste unten wechselt zu „Hören“')
    page.locator('#menu-btn').click()
    page.wait_for_timeout(350)
    opened = page.evaluate("document.body.classList.contains('menu-open')") and page.locator('#nav a', has_text='System').is_visible()
    page.keyboard.press('Escape')
    page.wait_for_timeout(350)
    ok(opened and not page.evaluate("document.body.classList.contains('menu-open')"), f'{tag}: „Menü“ öffnet alle Bereiche, Esc schließt')


def run_device(pw, base, engine, name, opts):
    tag = f'{engine} {name}'
    try:
        browser = getattr(pw, engine).launch()
    except Exception as e:  # Browser nicht installiert oder Bibliotheken fehlen
        print(f'übersprungen: {tag}: {str(e).splitlines()[0]}')
        return None
    ctx = browser.new_context(**opts)
    page = ctx.new_page()
    errors = []
    page.on('console', lambda m: errors.append(m.text) if m.type == 'error' else None)
    page.on('pageerror', lambda e: errors.append(str(e)))
    before = fails
    shoot = SHOTS and (name == 'iPhone SE' or engine == 'firefox')
    for sec in SECTIONS:
        errors.clear()
        goto(page, base, sec)
        over = page.evaluate('document.documentElement.scrollWidth - innerWidth')
        ok(not errors and over <= 0, f'{tag} #/{sec}: ohne Konsolenfehler, ohne Überlaufen ({over} px){" " + str(errors[:2]) if errors else ""}')
        if shoot:
            page.screenshot(path=os.path.join(SHOTS, f'{engine}-{name.replace(" ", "")}-{sec or "home"}.png'), full_page=True)
        check_popover(page, f'{tag} #/{sec}')
    goto(page, base, 'speaker')
    btn = page.locator('#view button.info:visible').nth(1)
    btn.scroll_into_view_if_needed()
    page.wait_for_timeout(150)
    btn.click()
    page.wait_for_timeout(200)
    if shoot:
        page.screenshot(path=os.path.join(SHOTS, f'{engine}-{name.replace(" ", "")}-popover.png'))
    page.keyboard.press('Escape')
    goto(page, base, '')
    check_bottom_bar(page, tag)
    ok(not errors, f'{tag}: auch beim Bedienen keine Konsolenfehler {errors[:2]}')
    ctx.close()
    browser.close()
    return fails == before


def old_browser(pw, base):
    browser = pw.chromium.launch()
    for strip in (False, True):
        page = browser.new_page()
        if strip:
            page.add_init_script('delete Element.prototype.replaceChildren')
        page.goto(base + '/#/')
        page.wait_for_timeout(500)
        shown = page.locator('.oldbrowser').count() > 0 and page.locator('.oldbrowser').is_visible()
        text = page.locator('.oldbrowser').inner_text() if shown else ''
        if strip:
            ok(shown and "too old for the speaker's page" in text, f'ohne replaceChildren: ruhiger Hinweis ({text!r})')
        else:
            ok(not shown, 'aktueller Browser: kein Hinweis')
        page.close()
    browser.close()


def first_run(pw, base):
    browser = pw.chromium.launch()
    ctx = browser.new_context(**pw.devices['Pixel 7'])
    page = ctx.new_page()
    puts = []

    def status(route):
        r = route.fetch()
        j = r.json()
        j['webDefaultPassword'] = True
        route.fulfill(response=r, body=json.dumps(j))

    def writes(route):
        if route.request.method == 'GET':
            route.continue_()
            return
        puts.append((route.request.url.split('/api/settings/')[1], route.request.post_data_json))
        route.fulfill(status=200, body='{}', content_type='application/json')
    page.route('**/api/status', status)
    page.route('**/api/settings/**', writes)
    page.goto(base + '/#/setup')
    page.wait_for_selector('#c-fr')
    ok(page.locator('#fr-pw').is_visible(), 'erste Einrichtung: beginnt mit dem Passwort')
    page.route('**/api/confirm', lambda r: r.fulfill(status=200, body='{}', content_type='application/json'))
    page.fill('#fr-cur', 'altes-passwort')
    page.fill('#fr-pw', 'neues-passwort')
    page.click('#fr-next')
    page.check('input[name="fr-link"][value="esphome"]')
    page.click('#fr-next')
    page.fill('#fr-name', 'Living Room Speaker')
    page.click('#fr-next')
    ok('sign in again' in page.locator('#c-fr').inner_text(), 'erste Einrichtung: letzter Schritt sagt, dass das Passwort abmeldet')
    with page.expect_navigation():
        page.click('#fr-next')
    names = [p for p, _ in puts]
    ok(names[-1] == 'device' and puts[-1][1] == {'webPassword': 'neues-passwort', 'currentPassword': 'altes-passwort'}, f'erste Einrichtung: Passwort zuletzt ({names})')
    ok(('haLink', {'link': 'esphome'}) in puts and ('setup', {'done': True}) in puts, 'erste Einrichtung: Anbindung und „eingerichtet“ gespeichert')
    ctx.close()
    browser.close()


def ha_without_token(pw, base):
    """Adresse von Home Assistant ohne Token: der Dienst lehnte /api/ha/options mit 400 ab (Konsolenfehler); die Seite
    fragt dann gar nicht erst."""
    browser = pw.chromium.launch()
    page = browser.new_page()
    errors, asked = [], []
    page.on('console', lambda m: errors.append(m.text) if m.type == 'error' else None)

    def settings(route):
        r = route.fetch()
        j = r.json()
        j['settings']['homeAssistant'].pop('tokenSet', None)
        route.fulfill(response=r, body=json.dumps(j))

    def options(route):
        asked.append(route.request.url)
        route.fulfill(status=400, body='{"error":"address and token required"}', content_type='application/json')
    page.route('**/api/settings', settings)
    page.route('**/api/ha/options', options)
    goto(page, base, 'ha')
    ok(not asked and not errors, f'Adresse ohne Token: keine Abfrage der Listen, keine Konsolenfehler ({asked}, {errors[:2]})')
    page.close()
    browser.close()


def main():
    binary, world = sys.argv[1], sys.argv[2]
    if SHOTS:
        os.makedirs(SHOTS, exist_ok=True)
    proc, base = start_demo(binary, world)
    passed, skipped = [], []
    try:
        with sync_playwright() as pw:
            for engine, name, opts in devices(pw):
                r = run_device(pw, base, engine, name, opts)
                (skipped if r is None else passed if r else []).append(f'{engine} {name}')
            if any(p.startswith('chromium') for p in passed):
                old_browser(pw, base)
                first_run(pw, base)
                ha_without_token(pw, base)
            else:
                print('übersprungen: Hinweis bei altem Browser und erste Einrichtung (brauchen Chromium)')
    finally:
        proc.kill()
    print('bestanden: ' + (', '.join(passed) or '-'))
    if skipped:
        print('übersprungen: ' + ', '.join(skipped))
    sys.exit(1 if fails else 0)


if __name__ == '__main__':
    main()
