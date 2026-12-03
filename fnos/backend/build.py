#!/usr/bin/env python3
"""Build the pinned FlClash-web backend with the fnOS Unix socket transport."""

import argparse
import os
from pathlib import Path
import shutil
import subprocess


BASE = Path(__file__).resolve().parent
FLCLASH_COMMIT = "deba70d80d2af509171f9c6465de9d14719f0399"
META_COMMIT = "fea29264f541cba170bb8b7dda84697aa1dbcc3b"
WEB_COMMIT = "316ac867ce4aa88866ca40c0e220660ac6af2d9c"
VERSION = "0.9.5"


def run(*args, cwd=None, env=None, capture=False):
    return subprocess.run(args, cwd=cwd, env=env, check=True, text=True,
                          capture_output=capture).stdout


def checkout(path, remote, commit):
    if not (path / ".git").exists():
        path.mkdir(parents=True, exist_ok=True)
        run("git", "init", "-q", cwd=path)
    current = subprocess.run(("git", "rev-parse", "--verify", "--quiet", "HEAD"), cwd=path,
                             capture_output=True, text=True, check=False).stdout.strip()
    if current != commit:
        run("git", "fetch", "-q", "--depth", "1", remote, commit, cwd=path)
        run("git", "-c", "advice.detachedHead=false", "checkout", "-q", "--detach",
            commit, cwd=path)
    actual = run("git", "rev-parse", "HEAD", cwd=path, capture=True).strip()
    if actual != commit:
        raise RuntimeError(f"Unexpected source revision in {path}: {actual}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--go", default="go", help="Go 1.27 toolchain executable")
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()

    flclash = BASE / ".work-flclash"
    upstream = BASE / ".work-web"
    checkout(flclash, "https://github.com/concord-net/FlClash.git", FLCLASH_COMMIT)
    checkout(flclash / "core" / "Clash.Meta", "https://github.com/chen08209/Clash.Meta.git",
             META_COMMIT)
    checkout(upstream, "https://github.com/libzonda/FlClash-web.git", WEB_COMMIT)

    core = flclash / "core"
    overlay = upstream / "overlay" / "core"
    shutil.copytree(overlay, core, dirs_exist_ok=True)
    shutil.copyfile(BASE / "web_listener_fnos.go", core / "web_listener_fnos.go")
    shutil.copyfile(BASE / "web_paths_fnos.go", core / "web_paths_fnos.go")
    shutil.copyfile(BASE / "web_paths_fnos_test.go", core / "web_paths_fnos_test.go")
    server = core / "web_server.go"
    contents = server.read_text(encoding="utf-8")
    patches = [
        (
            "return http.ListenAndServe(opts.ListenAddr, mux)",
            "return serveWebListener(opts.ListenAddr, mux)",
            "The pinned upstream Web listener entry point changed",
        ),
        (
            "call.Arguments = rewriteVirtualPathsInArguments(call.Arguments)",
            "call.Arguments = rewriteVirtualPathsInArgumentsFnOS(call.Arguments)",
            "The pinned upstream Web RPC argument rewriter changed",
        ),
        (
            'body = bytes.ReplaceAll(body, []byte("/data/"), []byte(filepath.ToSlash(webDataDir)+"/"))',
            "body = rewriteConfigYAMLDataDirFnOS(body)",
            "The pinned upstream config.yaml data-dir rewriter changed",
        ),
    ]
    for original, replacement, message in patches:
        if contents.count(original) != 1:
            raise RuntimeError(message)
        contents = contents.replace(original, replacement)
    server.write_text(contents, encoding="utf-8")

    command = core / "cmd" / "flclash-web"
    main_source = command / "main.go"
    contents = main_source.read_text(encoding="utf-8")
    original = "seedGeoDataFiles(*dataDir, subFS)"
    if contents.count(original) != 1:
        raise RuntimeError("The pinned upstream geodata entry point changed")
    main_source.write_text(contents.replace(original, """if *webDir != "" {
		seedGeoDataFiles(*dataDir, os.DirFS(*webDir))
	} else {
		seedGeoDataFiles(*dataDir, subFS)
	}"""), encoding="utf-8")
    embedded = command / "web_dist"
    embedded.mkdir(exist_ok=True)
    (embedded / "README.txt").write_text("Pass --web-dir with the packaged FlClash Web assets.\n",
                                         encoding="utf-8")

    output = args.output.resolve()
    output.parent.mkdir(parents=True, exist_ok=True)
    settings = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="amd64", GOAMD64="v1")
    run(args.go, "build", "-trimpath", "-buildvcs=false", "-tags", "with_gvisor", "-ldflags",
        f"-w -s -X main.Version={VERSION}", "-o", str(output), "./cmd/flclash-web", cwd=core,
        env=settings)
    print(output)


if __name__ == "__main__":
    main()
