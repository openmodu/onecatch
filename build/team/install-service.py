#!/usr/bin/env python3
"""Install or remove the OneCatch scheduler for the current login user."""
import argparse
import os
import pathlib
import plistlib
import subprocess
import sys

parser = argparse.ArgumentParser()
parser.add_argument("action", choices=["install", "remove"])
parser.add_argument("--binary", type=pathlib.Path)
parser.add_argument("--data-dir", type=pathlib.Path, default=pathlib.Path.home() / ".onecatch")
args = parser.parse_args()
if args.action == "install":
    if args.binary is None or not args.binary.is_file() or not os.access(args.binary, os.X_OK):
        parser.error("--binary must identify the installed OneCatch executable")
    command = [str(args.binary.resolve()), "team-daemon", "--data-dir", str(args.data_dir.resolve())]

def run(*argv):
    subprocess.run(argv, check=True)

if sys.platform == "linux":
    name = "onecatch-team.service"
    target = pathlib.Path(os.getenv("XDG_CONFIG_HOME") or pathlib.Path.home() / ".config") / "systemd/user" / name
    if args.action == "install":
        def quote(word):
            if any(ord(c) < 32 for c in word):
                raise ValueError("unsupported control character in path")
            return '"' + word.replace('\\', '\\\\').replace('"', '\\"').replace('%', '%%').replace('$', '$$') + '"'
        content = "[Unit]\nDescription=OneCatch local team\n[Service]\nExecStart=" + " ".join(map(quote, command)) + "\nCPUWeight=50\nNice=5\nRestart=on-failure\nRestartSec=5\n[Install]\nWantedBy=default.target\n"
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(content)
        run("systemctl", "--user", "daemon-reload")
        run("systemctl", "--user", "enable", "--now", name)
        run("systemctl", "--user", "restart", name)
    elif target.exists():
        run("systemctl", "--user", "disable", "--now", name)
        target.unlink()
        run("systemctl", "--user", "daemon-reload")
elif sys.platform == "darwin":
    name = "org.openmodu.onecatch.team"
    domain = f"gui/{os.getuid()}"
    target = pathlib.Path.home() / "Library/LaunchAgents" / (name + ".plist")
    if subprocess.run(["launchctl", "print", domain + "/" + name], capture_output=True).returncode == 0:
        run("launchctl", "bootout", domain + "/" + name)
    if args.action == "install":
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_bytes(plistlib.dumps(dict(Label=name, ProgramArguments=command, RunAtLoad=True, Nice=5, KeepAlive=dict(SuccessfulExit=False), ThrottleInterval=5)))
        run("launchctl", "bootstrap", domain, str(target))
    else:
        target.unlink(missing_ok=True)
else:
    parser.error("service installation supports Linux and macOS")
