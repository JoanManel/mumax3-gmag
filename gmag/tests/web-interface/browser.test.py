"""Real Chromium rendering and interaction test with synthetic HTTP responses.
Run with Python Playwright and an installed Chromium/Chrome. No production,
real GPU, or authority credentials; native HTTP tests cover the backend.
"""
import json
import os
import shutil
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from playwright.sync_api import sync_playwright, expect

ROOT = Path(__file__).resolve().parents[3] / "cmd/mumax3-server"
SECRET = "synthetic-browser-only"
JOBS = [
    dict(User=f"user-{u:02}", Job=f"user-{u:02}/job-{j:04}.mx3",
         State="completed" if j % 3 else "uncertain", InputPresent=True,
         OutputPresent=j % 3 != 0, DurationNS="1s")
    for u in range(24) for j in range(100)
]
STATE = {"mode": "standalone", "unavailable": False, "mutation": 0, "trusted": False, "job_actions": []}
CSP = "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

class Fixture(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def send(self, body, content_type="application/json", status=200):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("Content-Security-Policy", CSP)
        if content_type == "application/octet-stream":
            self.send_header("Content-Disposition", 'attachment; filename="table.txt"')
        self.end_headers()
        self.wfile.write(body)

    def json(self, data, status=200):
        self.send(json.dumps(data).encode(), status=status)

    def do_GET(self):
        static = {
            "/dashboard": ("origin_dashboard.html", "text/html"),
            "/dashboard.js": ("origin_dashboard.js", "text/javascript"),
            "/": ("internal/controlhttp/index.html", "text/html"),
            "/control.js": ("internal/controlhttp/control.js", "text/javascript")
        }
        if self.path in static:
            name, mime = static[self.path]
            data = (ROOT / name).read_bytes()
            if STATE["trusted"] and mime == "text/html":
                data = data.replace(b"<!-- GMAG_BROWSER_ACCESS -->", b'<meta name="gmag-browser-access" content="fixture-capability">')
            self.send(data, mime)
        elif self.path == "/control/v1/status":
            self.control()
        else:
            self.json({}, 404)

    def control(self):
        if self.headers.get("Authorization") != "Bearer " + SECRET and not (STATE["trusted"] and self.headers.get("X-GMAG-Browser") == "fixture-capability"):
            self.json({}, 401)
            return
        if STATE["unavailable"]:
            self.json({}, 503)
            return
        mode = STATE["mode"]
        gpu = dict(Identity=dict(UUID="GPU-fixture", Slot=0), Enabled=True,
                   ExternalAllowed=False, Activity="running", Healthy=True,
                   Uncertain=False, Eligible=False, LocalDrained=False,
                   JobID="user-00/job-0001.mx3", Token={"OperationID": "fixture"})
        self.json(dict(Mode=mode, ManualReadOnly=mode == "managed", Stopping=False,
                       Session="fixture", Revision="1", GPUs=[gpu]))

    def do_POST(self):
        if self.headers.get("Authorization") != "Bearer " + SECRET and not (STATE["trusted"] and self.headers.get("X-GMAG-Browser") == "fixture-capability"):
            self.json({}, 401)
            return
        data = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if self.path.startswith("/control/v1/"):
            STATE["mutation"] += 1
            self.json({}, 409)
        elif self.path == "/gmag/v1/dashboard-history":
            rows = [j for j in JOBS if j["Job"] > data["After"]]
            page = rows[:data["Limit"]]
            if STATE["trusted"] and not data["After"]:
                page[0] = dict(page[0], State="active", SimulationGUI="https://192.0.2.1:35500/gmag-open/"+"a"*32)
                page[1] = dict(page[1], State="active", SimulationGUI="javascript:alert(1)")
            self.json(dict(Protocol="gmag-mumax-origin-history/1", Jobs=page,
                           Next=page[-1]["Job"] if len(rows)>len(page) else "",
                           Counts={"completed": 1584, "uncertain": 816},
                           JobActions=STATE["trusted"], Total=len(JOBS), ObservedAt="2026-01-01T00:00:00Z"))
        elif self.path in ("/gmag/v1/dashboard-reload", "/gmag/v1/dashboard-rerun"):
            action = self.path.rsplit("-",1)[1]
            STATE["job_actions"].append((action,data))
            self.json(dict(Protocol="gmag-mumax-job-action/1", Action=action,
                           NewJob="user-00/gmag-rerun-"+data.get("RequestID","")+"/job-0002.mx3" if action=="rerun" else ""))
        elif self.path == "/gmag/v1/dashboard-results":
            directory = data["Directory"]
            entries = ([dict(Name="table.txt", Directory=False, Bytes=9)]
                       if directory else [dict(Name="nested", Directory=True, Bytes=0)])
            self.json(dict(Protocol="gmag-mumax-origin-results/1", Job=data["Job"],
                           Directory=directory, Entries=entries, Next="",
                           Evidence="recorded_completion_metadata_matches_bytes_not_reverified",
                           DownloadLimit=67108864))
        elif self.path == "/gmag/v1/dashboard-download":
            self.send(b"synthetic", "application/octet-stream")
        else:
            self.json({}, 404)

def connect(page):
    page.locator("#login summary").click()
    page.locator("#token").fill(SECRET)
    page.locator("#connect").click()

def check_layout(page):
    for width in (1440, 390):
        page.set_viewport_size({"width":width, "height":900})
        layout = page.evaluate("""() => {
          const s=document.querySelector('#user-jobs').getBoundingClientRect();
          const d=[...document.querySelectorAll('#users > details')].filter(e=>!e.hidden).map(e=>e.getBoundingClientRect());
          return {width:document.documentElement.scrollWidth, viewport:innerWidth,
                  columns:getComputedStyle(document.querySelector('.upper')).gridTemplateColumns.split(' ').length,
                  single:d.every((r,i)=>Math.abs(r.x-d[0].x)<1 && Math.abs(r.width-d[0].width)<1 && (i===0||r.top>=d[i-1].bottom-1)),
                  below:s.top>=document.querySelector('.upper').getBoundingClientRect().bottom}
        }""")
        assert layout["width"] <= layout["viewport"] + 1, layout
        assert layout["columns"] == (2 if width==1440 else 1), layout
        assert layout["single"] and layout["below"], layout

def main():
    binary = os.environ.get("CHROME_BIN") or shutil.which("google-chrome") or shutil.which("chromium")
    if not binary:
        raise RuntimeError("Set CHROME_BIN to installed Chromium/Chrome")
    server = ThreadingHTTPServer(("127.0.0.1", 0), Fixture)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    base = f"http://127.0.0.1:{server.server_port}"
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch(executable_path=binary, headless=True)
            page = browser.new_page(viewport={"width":1440,"height":900},accept_downloads=True)
            errors = []
            page.on("pageerror", lambda e: errors.append(str(e)))
            page.goto(base+"/dashboard")
            connect(page)
            expect(page.locator("#progress")).to_contain_text("100 loaded")
            expect(page.locator("#reload-queue")).to_be_hidden()
            expect(page.get_by_role("button",name="Run again (original inputs)")).to_have_count(0)
            for n in range(2,25):
                page.locator("#more").click()
                expect(page.locator("#progress")).to_contain_text(f"{n*100} loaded;")
            expect(page.locator("#users > details")).to_have_count(24)
            expect(page.locator("#users tbody > tr")).to_have_count(2400)
            check_layout(page)
            page.locator("#users summary").first.click()
            page.locator("#filter").fill("job-0001.mx3")
            expect(page.locator("#matches")).to_have_text("24 of 2400 loaded jobs match")
            page.locator("#state-filter").select_option("uncertain")
            expect(page.locator("#matches")).to_have_text("0 of 2400 loaded jobs match")
            page.locator("#state-filter").select_option("")
            first = page.locator("#users details").first
            first.get_by_role("button",name="Browse results").first.click()
            first.get_by_role("button",name="Open nested").click()
            with page.expect_download() as downloaded:
                first.get_by_role("button",name="Download table.txt (9 bytes)").click()
            assert downloaded.value.suggested_filename == "table.txt"
            assert downloaded.value.path().read_bytes() == b"synthetic"
            page.locator("#filter").fill("")
            page.locator("#refresh").click()
            expect(page.locator("#progress")).to_contain_text("100 loaded;")
            assert page.locator("#users details").first.evaluate("(e)=>e.open")
            page.locator("#disconnect").click()
            expect(page.locator("#users > details")).to_have_count(0)
            assert page.evaluate("()=>[...Object.values(localStorage),...Object.values(sessionStorage)].every(v=>!v.includes('synthetic-browser-only'))")
            page.goto(base+"/")
            connect(page)
            expect(page.locator("#mode")).to_contain_text("Standalone")
            expect(page.get_by_role("button",name="Disable all GPUs")).to_be_visible()
            # A stale command is rejected and status must be refreshed, not retried.
            page.get_by_role("button",name="Disable",exact=True).click()
            expect(page.locator("#message")).to_contain_text("State changed")
            assert STATE["mutation"] == 1
            STATE["mode"]="managed"
            expect(page.locator("#mode")).to_contain_text("Managed",timeout=10000)
            expect(page.locator("#actions button")).to_have_count(0)
            expect(page.locator("#rows button")).to_have_count(0)
            STATE["unavailable"]=True
            expect(page.locator("#mode")).to_contain_text("unknown",timeout=10000)
            expect(page.locator("#rows button")).to_have_count(0)
            STATE.update(trusted=True, unavailable=False, mode="standalone")
            page.goto(base+"/")
            expect(page.locator("#mode")).to_contain_text("Standalone")
            expect(page.locator("#token")).to_have_count(0)
            expect(page.get_by_role("button",name="Disable",exact=True)).to_be_visible()
            STATE["mode"]="managed"
            expect(page.locator("#mode")).to_contain_text("Managed",timeout=10000)
            expect(page.locator("#rows button")).to_have_count(0)
            page.goto(base+"/dashboard")
            expect(page.locator("#progress")).to_contain_text("100 loaded")
            expect(page.locator("#token")).to_have_count(0)
            page.locator("#users summary").first.click()
            links=page.get_by_role("link",name="Open simulation GUI (if ready)")
            expect(links).to_have_count(1)
            expect(links).to_have_attribute("href","https://192.0.2.1:35500/gmag-open/"+"a"*32)
            page.locator("#reload-queue").click()
            expect(page.locator("#message")).to_have_text("Queue reloaded.")
            assert STATE["job_actions"] == [("reload", {})]
            page.once("dialog", lambda dialog: dialog.accept())
            page.get_by_role("button",name="Run again (original inputs)").first.click()
            expect(page.locator("#message")).to_contain_text("New queued job:")
            action,body=STATE["job_actions"][-1]
            assert action=="rerun" and body["Job"]=="user-00/job-0002.mx3"
            assert len(body["RequestID"])==32 and all(ch in "0123456789abcdef" for ch in body["RequestID"])
            assert len(STATE["job_actions"])==2
            assert not errors, errors
            browser.close()
    finally:
        server.shutdown()
        server.server_close()
        thread.join()
    print("Real Chromium fixture: 2400 jobs, 24 users, desktop/mobile layout, filters, download, refresh, managed fence and unavailable status passed.")

if __name__ == "__main__":
    main()
