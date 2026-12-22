"""Start/stop the original Rage of Mages dedicated server (ROM.EXE -internetserver).

Usage: python server.py [start|stop|restart|status]   (default: start)
Prints one ASCII line; exit code 0 on success.
"""
import ctypes
import ctypes.wintypes as wt
import os
import subprocess
import sys
import time
from PIL import ImageGrab

PORT = 16415
PORT_ALT = 16671
DEFAULT_DIR = r"C:\GOG Games\Rage of Mages"

u = ctypes.windll.user32
k = ctypes.windll.kernel32

k.OpenProcess.restype = wt.HANDLE
k.OpenProcess.argtypes = [wt.DWORD, wt.BOOL, wt.DWORD]
k.CloseHandle.restype = wt.BOOL
k.CloseHandle.argtypes = [wt.HANDLE]
k.QueryFullProcessImageNameW.restype = wt.BOOL
k.QueryFullProcessImageNameW.argtypes = [wt.HANDLE, wt.DWORD, wt.LPWSTR, ctypes.POINTER(wt.DWORD)]
k.TerminateProcess.restype = wt.BOOL
k.TerminateProcess.argtypes = [wt.HANDLE, wt.UINT]
u.GetForegroundWindow.restype = wt.HWND
u.GetWindowThreadProcessId.restype = wt.DWORD
u.GetWindowThreadProcessId.argtypes = [wt.HWND, ctypes.POINTER(wt.DWORD)]
u.IsWindowVisible.argtypes = [wt.HWND]
u.GetWindowRect.argtypes = [wt.HWND, ctypes.POINTER(wt.RECT)]
u.EnumWindows.argtypes = [ctypes.c_void_p, wt.LPARAM]
u.SetCursorPos.argtypes = [ctypes.c_int, ctypes.c_int]
u.mouse_event.argtypes = [wt.DWORD, wt.DWORD, wt.DWORD, wt.DWORD, ctypes.c_size_t]
u.GetSystemMetrics.argtypes = [ctypes.c_int]

_WNDENUM = ctypes.WINFUNCTYPE(wt.BOOL, wt.HWND, wt.LPARAM)


def rom_dir():
    d = os.environ.get("ROM_DIR")
    if d:
        return d
    try:
        import winreg
        with winreg.OpenKey(winreg.HKEY_LOCAL_MACHINE, r"SOFTWARE\WOW6432Node\1C\Allods") as key:
            d, _ = winreg.QueryValueEx(key, "INSTALLDIR")
            if d and os.path.exists(os.path.join(d, "ROM.EXE")):
                return d
    except OSError:
        pass
    return DEFAULT_DIR


def listeners():
    r = subprocess.run(["netstat", "-ano", "-p", "TCP"], capture_output=True, text=True)
    res = {}
    for line in r.stdout.splitlines():
        p = line.split()
        if len(p) >= 5 and p[0] == "TCP" and p[3] == "LISTENING":
            host, _, port = p[1].rpartition(":")
            if port.isdigit():
                res.setdefault(int(port), []).append((host, int(p[4])))
    return res


def proc_image(pid):
    h = k.OpenProcess(0x1000, False, pid)
    if not h:
        return ""
    try:
        buf = ctypes.create_unicode_buffer(1024)
        n = wt.DWORD(1024)
        if not k.QueryFullProcessImageNameW(h, 0, buf, ctypes.byref(n)):
            return ""
        return buf.value
    finally:
        k.CloseHandle(h)


def server_pid():
    for host, pid in listeners().get(PORT, []):
        if host in ("0.0.0.0", "::") and os.path.basename(proc_image(pid)).lower() == "rom.exe":
            return pid
    return None


def wildcard_owner(port):
    for host, pid in listeners().get(port, []):
        if host in ("0.0.0.0", "::"):
            return pid
    return None


def ports_ok(pid, timeout=3.0):
    deadline = time.time() + timeout
    while True:
        ls = listeners()
        ok = lambda port: any(h in ("0.0.0.0", "::") and p == pid for h, p in ls.get(port, []))
        if ok(PORT) and ok(PORT_ALT):
            return True
        if time.time() >= deadline:
            return False
        time.sleep(0.15)


def kill_pid(pid):
    h = k.OpenProcess(1, False, pid)
    if h:
        k.TerminateProcess(h, 1)
        k.CloseHandle(h)


def find_window(pid):
    found = []

    def cb(h, _):
        p = wt.DWORD()
        u.GetWindowThreadProcessId(h, ctypes.byref(p))
        if p.value == pid and u.IsWindowVisible(h):
            r = wt.RECT()
            u.GetWindowRect(h, ctypes.byref(r))
            if r.right - r.left > 100:
                found.append(h)
        return True

    u.EnumWindows(_WNDENUM(cb), 0)
    return found[0] if found else None


def bright():
    im = ImageGrab.grab(bbox=(0, 0, 430, 150)).convert("L")
    return sum(im.histogram()[21:])


def in_game(h):
    return bool(h) and int(u.GetForegroundWindow() or 0) == int(h) and u.GetSystemMetrics(0) <= 800


def click(x, y):
    u.SetCursorPos(x, y)
    time.sleep(0.4)
    u.mouse_event(0x0002, 0, 0, 0, 0)
    time.sleep(0.25)
    u.mouse_event(0x0004, 0, 0, 0, 0)


def accepts_map(h, timeout=12.0):
    """Wait for map-selection dialog, click 'Accept', wait for server console."""
    deadline = time.time() + timeout
    while time.time() < deadline:
        if in_game(h):
            b = bright()
            if 500 < b < 5000:
                return True
            if b > 5000:
                img = ImageGrab.grab().convert("L")
                if img.size == (640, 480):
                    # The dialog is drawn full-screen (no margins) for ~4s while
                    # the display mode settles; clicks then crash or are ignored.
                    # 'Принять' button: ~37.8% width, ~91.6% height of the dialog bbox
                    bbox = img.point(lambda v: 255 if v > 16 else 0).getbbox()
                    if bbox and bbox != (0, 0, 640, 480):
                        x0, y0, x1, y1 = bbox
                        click(round(x0 + 0.378 * (x1 - x0)), round(y0 + 0.916 * (y1 - y0)))
        time.sleep(0.3)
    return False


def cmd_start():
    pid = server_pid()
    if pid:
        h = find_window(pid)
        if h and in_game(h) and 500 < bright() < 5000:
            print(f"READY pid={pid} existing")
            return 0
        if not h:
            print(f"ERROR: pid={pid} listens on {PORT} but has no window")
            return 1
        if not accepts_map(h):
            print(f"ERROR: server pid={pid} did not reach map console")
            return 1
        if not ports_ok(pid, 1.0):
            print(f"ERROR: ports {PORT}/{PORT_ALT} are not listening for pid={pid}")
            return 1
        print(f"READY pid={pid} existing")
        return 0
    for port in (PORT, PORT_ALT):
        owner = wildcard_owner(port)
        if owner:
            print(f"ERROR: 0.0.0.0:{port} is busy by pid={owner} ({os.path.basename(proc_image(owner)) or '?'})")
            return 1
    d = rom_dir()
    exe = os.path.join(d, "ROM.EXE")
    if not os.path.exists(exe):
        print(f"ERROR: ROM.EXE not found in {d} (set ROM_DIR)")
        return 1
    p = subprocess.Popen([exe, "-internetserver"], cwd=d, close_fds=True,
                         stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    pid = p.pid
    h = None
    deadline = time.time() + 10
    while time.time() < deadline:
        h = find_window(pid)
        if h:
            break
        if p.poll() is not None:
            print(f"ERROR: ROM.EXE exited with code {p.returncode}")
            return 1
        time.sleep(0.1)
    if not h:
        kill_pid(pid)
        print("ERROR: game window did not appear within 10s")
        return 1
    if not accepts_map(h):
        b = bright() if in_game(h) else -1
        kill_pid(pid)
        print(f"ERROR: map dialog was not accepted (state={b}); is the desktop interactive/unlocked?")
        return 1
    if not ports_ok(pid):
        kill_pid(pid)
        print(f"ERROR: console shown but ports {PORT}/{PORT_ALT} are not listening for pid={pid}")
        return 1
    print(f"READY pid={pid}")
    return 0


def cmd_stop():
    pid = server_pid()
    if not pid:
        print("NOT_RUNNING")
        return 0
    kill_pid(pid)
    deadline = time.time() + 5
    while time.time() < deadline and server_pid():
        time.sleep(0.1)
    if server_pid():
        print(f"ERROR: failed to stop pid={pid}")
        return 1
    print(f"STOPPED pid={pid}")
    return 0


def cmd_status():
    pid = server_pid()
    if not pid:
        print("NOT_RUNNING")
        return 0
    h = find_window(pid)
    if h and in_game(h):
        b = bright()
        screen = "console" if 500 < b < 5000 else ("dialog" if b > 5000 else "loading")
    else:
        screen = "background"
    ports = "ok" if ports_ok(pid, 0.2) else "incomplete"
    print(f"RUNNING pid={pid} ports={ports} screen={screen}")
    return 0


def main():
    action = (sys.argv[1] if len(sys.argv) > 1 else "start").lower()
    if action == "start":
        return cmd_start()
    if action == "stop":
        return cmd_stop()
    if action == "restart":
        cmd_stop()
        return cmd_start()
    if action == "status":
        return cmd_status()
    print(f"ERROR: unknown action {action!r} (use start|stop|restart|status)")
    return 2


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as e:
        print(f"ERROR: {type(e).__name__}: {e}")
        sys.exit(1)
