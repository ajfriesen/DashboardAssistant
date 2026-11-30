"""Drive the screenshots test's Home Assistant: onboard it, pair the device,
and photograph its pages. Runs on the `ha` node of tests/screenshots.nix.

    ha.py onboard                  -> prints a long-lived access token
    ha.py pair TOKEN HOST          -> adds the device by address and gives it a
                                      few pages, prints the entry
    ha.py device TOKEN             -> prints the device's registry id
    ha.py shoot TOKEN LOCALE DIR   -> writes one PNG per page in PAGES and per
                                      dialog in DIALOGS to DIR

Everything goes through Home Assistant's own APIs, the ones its frontend uses:
REST for onboarding and the config flow, the websocket for the rest.
"""

import asyncio
import json
import sys
import time
import urllib.parse
import urllib.request

import websockets

BASE = "http://localhost:8123"
CLIENT_ID = f"{BASE}/"

#: The Home Assistant pages to photograph, as (file name, path). `{device}` is
#: the device's registry id. Add a page here and it appears in both languages
#: on the next `just screenshots`. Each is taken once the device's name shows on
#: it, which every page about the device does.
PAGES = [
    ("ha-device", "/config/devices/device/{device}"),
    ("ha-integration", "/config/integrations/integration/dashboard_assistant"),
]

#: The integration's Configure dialogs to photograph, as (file name, steps).
#: Each starts from the integration's page, opens Configure, and takes its steps
#: in order: ("menu", option) picks a menu option, ("edit", n) opens the editor
#: of the nth page in the page list. Add one here and it appears in both
#: languages on the next `just screenshots`.
DIALOGS = [
    ("ha-options", []),
    ("ha-options-pages", [("menu", "pages")]),
    ("ha-options-page-ha", [("menu", "pages"), ("edit", 1)]),
    ("ha-options-page-website", [("menu", "pages"), ("edit", 2)]),
    ("ha-options-region", [("menu", "region")]),
]

#: The pages `pair` adds after the device's own, so the page list shows both
#: kinds: a Home Assistant page and a website. The first stays the device's, so
#: its home, and with it the device's own screenshots, is what pairing gives.
WEBSITE = {"name": "Weather radar", "url": "https://www.rainviewer.com/map.html"}

#: The browser window. Wide enough that the device page lays its cards out in
#: columns, as on a desktop; full-page shots grow down from here.
VIEWPORT = {"width": 1280, "height": 900}


def rest(method, path, payload=None, token=None, form=False):
    data, headers = None, {}
    if token:
        headers["Authorization"] = f"Bearer {token}"
    if payload is not None:
        if form:
            data = urllib.parse.urlencode(payload).encode()
            headers["Content-Type"] = "application/x-www-form-urlencoded"
        else:
            data = json.dumps(payload).encode()
            headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    with urllib.request.urlopen(req, timeout=60) as resp:
        body = resp.read()
        return json.loads(body) if body else None


async def ws(token, *commands):
    """Run websocket commands in order and return their results."""
    async with websockets.connect(BASE.replace("http", "ws") + "/api/websocket") as s:
        await s.recv()  # auth_required
        await s.send(json.dumps({"type": "auth", "access_token": token}))
        assert json.loads(await s.recv())["type"] == "auth_ok"
        results = []
        for i, cmd in enumerate(commands, start=1):
            await s.send(json.dumps({"id": i, **cmd}))
            while True:
                msg = json.loads(await s.recv())
                if msg.get("id") == i and msg.get("type") == "result":
                    break
            if not msg["success"]:
                raise RuntimeError(f"{cmd['type']}: {msg.get('error')}")
            results.append(msg["result"])
        return results


def onboard():
    """Walk onboarding as the frontend does, then mint a long-lived token."""
    code = rest(
        "POST",
        "/api/onboarding/users",
        {
            "client_id": CLIENT_ID,
            "name": "Admin",
            "username": "admin",
            "password": "screenshots",
            "language": "en",
        },
    )["auth_code"]
    tokens = rest(
        "POST",
        "/auth/token",
        {"grant_type": "authorization_code", "code": code, "client_id": CLIENT_ID},
        form=True,
    )
    access = tokens["access_token"]
    for step, payload in [
        ("core_config", {}),
        ("analytics", {}),
        ("integration", {"client_id": CLIENT_ID, "redirect_uri": f"{BASE}/?auth_callback=1"}),
    ]:
        rest("POST", f"/api/onboarding/{step}", payload, token=access)
    (llat,) = asyncio.run(
        ws(access, {"type": "auth/long_lived_access_token", "client_name": "screenshots", "lifespan": 365})
    )
    print(llat)


def remove_others(token):
    """Remove every integration but ours.

    Onboarding adds a few of its own (weather, radio, text to speech), some of
    them a while after it finishes. They need the internet or packages this
    Home Assistant leaves out, so they would fail and show as errors.
    """
    for entry in rest("GET", "/api/config/config_entries/entry", token=token):
        if entry["domain"] != "dashboard_assistant":
            rest("DELETE", f"/api/config/config_entries/entry/{entry['entry_id']}", token=token)


def pair(token, host):
    """Add the device by its address: the user flow, then one confirm.

    The same steps as Settings > Add integration, and the same pairing the
    bench's journey goes through, minus discovery, which has its own test there.
    """
    flow = rest(
        "POST",
        "/api/config/config_entries/flow",
        {"handler": "dashboard_assistant", "show_advanced_options": False},
        token=token,
    )
    for user_input in ({"host": host}, {}):
        flow = rest(
            "POST", f"/api/config/config_entries/flow/{flow['flow_id']}", user_input, token=token
        )
        if flow["type"] == "create_entry":
            break
        if flow.get("errors"):
            raise RuntimeError(f"pairing: {flow['errors']}")
    assert flow["type"] == "create_entry", flow
    entry = flow["result"]["entry_id"]
    add_pages(token, entry)
    print(entry)


def options(token, entry, *steps):
    """Start the entry's options flow and send it each step's input in turn.

    Returns the last step. Retried until the entry has loaded: right after
    pairing it is still setting up, and the flow aborts until it has.
    """
    for _ in range(60):
        flow = rest("POST", "/api/config/config_entries/options/flow", {"handler": entry}, token=token)
        if flow["type"] != "abort":
            break
        time.sleep(1)
    else:
        raise RuntimeError(f"options: {flow}")
    for user_input in steps:
        flow = rest(
            "POST", f"/api/config/config_entries/options/flow/{flow['flow_id']}", user_input, token=token
        )
        if flow.get("errors"):
            raise RuntimeError(f"options: {flow['errors']}")
    return flow


def add_pages(token, entry):
    """Append a Home Assistant page and a website to the device's pages."""
    form = options(token, entry, {"next_step_id": "pages"})
    (field,) = (f for f in form["data_schema"] if f["name"] == "pages")
    pages = field.get("default") or []
    taken = {p.get("ha_page") for p in pages}
    choices = field["selector"]["object"]["fields"]["ha_page"]["selector"]["select"]["options"]
    extra = next(c for c in choices if c["value"] not in taken)
    pages = [*pages, {"name": extra["label"], "ha_page": extra["value"]}, WEBSITE]
    flow = rest(
        "POST", f"/api/config/config_entries/options/flow/{form['flow_id']}", {"pages": pages}, token=token
    )
    assert flow["type"] == "create_entry", flow


def device(token):
    (devices,) = asyncio.run(ws(token, {"type": "config/device_registry/list"}))
    for d in devices:
        if any(i[0] == "dashboard_assistant" for i in d["identifiers"]):
            print(d["id"])
            return
    raise SystemExit("no Dashboard Assistant device in the registry")


async def _shoot(token, locale, out):
    from playwright.async_api import async_playwright

    remove_others(token)
    (devices,) = await ws(token, {"type": "config/device_registry/list"})
    ours = next(d for d in devices if any(i[0] == "dashboard_assistant" for i in d["identifiers"]))
    dev, name_by_user = ours["id"], ours["name_by_user"] or ours["name"]

    # Signed in the way `just inject-token` signs the kiosk in: the frontend
    # takes hassTokens from localStorage. A fresh context per run, so the
    # language comes from the browser's locale alone, as it does for a user who
    # never picked one.
    hass_tokens = {
        "access_token": token,
        "token_type": "Bearer",
        "expires_in": 315360000,
        "expires": int(time.time() * 1000) + 315360000000,
        "refresh_token": "",
        "clientId": None,
        "hassUrl": BASE,
    }
    async with async_playwright() as p:
        browser = await p.chromium.launch()
        ctx = await browser.new_context(viewport=VIEWPORT, locale=locale, color_scheme="light")
        await ctx.add_init_script(f"localStorage.setItem('hassTokens', {json.dumps(json.dumps(hass_tokens))});")
        page = await ctx.new_page()
        for name, path in PAGES:
            await page.goto(BASE + path.format(device=dev))
            # The frontend keeps a websocket open, so there is no network idle
            # to wait for. Wait for the device's name to render (text
            # selectors reach into the frontend's shadow DOM), then for the
            # late arrivals (icons, entity states) to settle.
            try:
                await page.get_by_text(name_by_user, exact=False).first.wait_for(timeout=60000)
            except Exception:
                # What the browser shows instead, beside the shots, to see why.
                await page.screenshot(path=f"{out}/{name}-not-ready.png")
                print(f"{out}/{name}-not-ready.png")
                print(f"{name}: {name_by_user!r} never showed at {page.url}", file=sys.stderr)
                raise
            await page.wait_for_timeout(5000)
            await page.screenshot(path=f"{out}/{name}.png", full_page=True)
            print(f"{out}/{name}.png")
        for name, steps in DIALOGS:
            try:
                await _dialog(page, name_by_user, steps)
            except Exception:
                await page.screenshot(path=f"{out}/{name}-not-ready.png")
                print(f"{out}/{name}-not-ready.png")
                print(f"{name}: a step failed at {page.url}", file=sys.stderr)
                raise
            await page.screenshot(path=f"{out}/{name}.png")
            print(f"{out}/{name}.png")
        await browser.close()


async def _dialog(page, name_by_user, steps):
    """Open the integration's Configure dialog and take `steps` in it.

    Buttons are found by the label the frontend gives them, looked up with its
    own localize, so the same steps work in every language.
    """

    async def localize(key):
        return await page.evaluate("k => document.querySelector('home-assistant').hass.localize(k)", key)

    async def settle(locator):
        await locator.first.wait_for(timeout=60000)
        await page.wait_for_timeout(2000)  # the dialog's animation

    flow = page.locator("dialog-data-entry-flow")
    first = "component.dashboard_assistant.options.step.init.menu_options.pages"
    # Opened until its menu shows and stays: the first time, Home Assistant
    # reloads the page a moment after it loaded, and the dialog goes with it.
    for _ in range(5):
        await page.goto(f"{BASE}/config/integrations/integration/dashboard_assistant")
        await page.get_by_text(name_by_user, exact=False).first.wait_for(timeout=60000)
        # Its launch screen covers the page, the device's name already showing
        # beneath it, until it has loaded. Anything opened before is hidden.
        await page.wait_for_function("!document.getElementById('ha-launch-screen')", timeout=60000)
        configure = await localize("ui.panel.config.integrations.config_entry.configure")
        await page.get_by_role("button", name=configure).first.click()
        # The menu is there before its labels: the dialog loads the
        # integration's translations first, showing "Loading…".
        await page.wait_for_function(
            "k => document.querySelector('home-assistant')?.hass?.localize(k)",
            arg=first,
            timeout=60000,
        )
        option = flow.locator("step-flow-menu").get_by_text(await localize(first), exact=True)
        await settle(option)
        await page.wait_for_timeout(3000)
        launching = await page.evaluate("!!document.getElementById('ha-launch-screen')")
        if not launching and await option.is_visible():
            break
    else:
        raise RuntimeError("the Configure dialog keeps closing")
    for step, arg in steps:
        if step == "menu":
            label = await localize(f"component.dashboard_assistant.options.step.init.menu_options.{arg}")
            await flow.locator("step-flow-menu").get_by_text(label, exact=True).first.click()
            await settle(flow.locator("step-flow-form ha-form"))
        elif step == "edit":
            edit = await localize("ui.common.edit")
            await flow.locator("ha-selector-object").get_by_role("button", name=edit).nth(arg).click()
            await settle(page.locator("dialog-form ha-form"))
        else:
            raise ValueError(step)


def main():
    cmd, *args = sys.argv[1:]
    if cmd == "onboard":
        onboard()
    elif cmd == "pair":
        pair(*args)
    elif cmd == "device":
        device(*args)
    elif cmd == "shoot":
        asyncio.run(_shoot(*args))
    else:
        raise SystemExit(f"unknown command {cmd}")


if __name__ == "__main__":
    main()
