#!/usr/bin/env python3
"""
懂片帝（dongpian.ai）与全部内置 TVBox 片源体检工具。

功能：
1. 调用 Go 体检命令检查 CineFlow 内置源（支持 `JUSTREAM_CINEFLOW_SITES_URL` 远程列表）的可用性、延迟、分类数及疑似广告提示。
2. 按 dongpian 插件签名协议从首页与各分类抽样影片，统计全部官方源与第三方直连源（provider_id）。
3. 检查每个第三方直连源的 m3u8 可用性、SSL 状态、AES-128 加密情况及 #EXT-X-DISCONTINUITY 插播断点数量。
4. 自动解码 TS 切片（支持 AES-128 解密与 PNG 伪装头跳过），为每个可用第三方源抽取：
   - 3 个正片时间点（15% / 45% / 75%），用于核验硬编码博彩水印与滚动跑马灯；
   - 1 个 #EXT-X-DISCONTINUITY 紧邻切片（若存在），用于核验切片插播广告。
5. 生成结构化报告（report.json / report.md）及分批网格预览图（grid_*.png）。

依赖：Python 3.10+、opencv-python (cv2)、Pillow (PIL)；如需解密 AES-128 切片需安装 cryptography。
默认输出目录：build.noindex/dongpian-audit（已被 .gitignore 忽略）。
"""

from __future__ import annotations

import argparse
import concurrent.futures
import hashlib
import hmac
import json
import os
import re
import secrets
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from typing import Any

BASE_URL = "https://www.dongpian.ai"
REPO_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
DEFAULT_HMAC_SECRET = "8b9a908a05eac640e1ee06f52acaa741bfe4ba9e004eeffdbeb635e532e06666"
UA = (
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) "
    "AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

HMAC_SECRET = DEFAULT_HMAC_SECRET

try:
    import cv2  # type: ignore
except ImportError:
    cv2 = None

try:
    from PIL import Image, ImageDraw  # type: ignore
except ImportError:
    Image = None
    ImageDraw = None

try:
    from cryptography.hazmat.primitives.ciphers import Cipher, algorithms, modes  # type: ignore
except ImportError:
    Cipher = None


def build_headers(method: str, path_and_query: str, secret: str) -> dict[str, str]:
    parsed = urllib.parse.urlparse(BASE_URL + path_and_query)
    pathname = parsed.path or "/"
    search = ("?" + parsed.query) if parsed.query else ""
    ts = str(int(time.time() * 1000))
    nonce = secrets.token_hex(16)
    canonical = f"{method.upper()}\n{pathname}{search}\n{ts}\n{nonce}"
    sig = hmac.new(secret.encode("utf-8"), canonical.encode("utf-8"), hashlib.sha256).hexdigest()
    return {
        "User-Agent": UA,
        "Accept": "application/json",
        "X-AI-Movie-Site-Host": "www.dongpian.ai",
        "x-ai-movie-timestamp": ts,
        "x-ai-movie-nonce": nonce,
        "x-ai-movie-signature": sig,
        "x-ai-movie-client-name": "movie-search-frontend",
        "x-ai-movie-client-version": "1.0.0",
        "x-ai-movie-protocol-version": "2026-07-05.library-v2.playback-v1",
    }


def refresh_hmac_secret() -> str:
    req = urllib.request.Request(BASE_URL + "/", headers={"User-Agent": UA})
    with urllib.request.urlopen(req, timeout=12) as resp:
        html = resp.read().decode("utf-8", "ignore")
    refs = re.findall(r'(?:src|href)=["\']([^"\']*assets/[^"\']+\.js[^"\']*)["\']', html, re.I)
    for ref in refs[:8]:
        url = urllib.parse.urljoin(BASE_URL + "/", ref)
        try:
            r = urllib.request.Request(url, headers={"User-Agent": UA})
            with urllib.request.urlopen(r, timeout=12) as resp:
                js = resp.read().decode("utf-8", "ignore")
            idx = js.find("x-ai-movie-signature")
            if idx >= 0:
                sl = js[max(0, idx - 512) : idx + 1024]
                m = re.search(r'["\']([0-9a-f]{64,68})["\']', sl)
                if m and len(set(m.group(1))) > 1:
                    return m.group(1)
        except Exception:
            pass
    return HMAC_SECRET


def signed_get(path_and_query: str, timeout: int = 10) -> Any:
    global HMAC_SECRET
    for attempt in range(2):
        req = urllib.request.Request(
            BASE_URL + path_and_query,
            headers=build_headers("GET", path_and_query, HMAC_SECRET),
        )
        try:
            with urllib.request.urlopen(req, timeout=timeout) as resp:
                return json.loads(resp.read().decode("utf-8"))
        except urllib.error.HTTPError as e:
            body = e.read().decode("utf-8", "ignore")
            if e.code == 401 and "invalid_request_signature" in body and attempt == 0:
                HMAC_SECRET = refresh_hmac_secret()
                continue
            raise RuntimeError(f"HTTP {e.code}: {body[:160]}")
    raise RuntimeError("signed_get exhausted retries")


def fetch_raw(
    url: str,
    timeout: int = 8,
    max_bytes: int = 4 * 1024 * 1024,
    insecure: bool = False,
) -> tuple[bytes, str]:
    ctx = ssl._create_unverified_context() if insecure else None
    req = urllib.request.Request(url, headers={"User-Agent": UA})
    with urllib.request.urlopen(req, timeout=timeout, context=ctx) as resp:
        return resp.read(max_bytes), resp.geturl()


def parse_media_m3u8(m3u8_text: str, base_url: str) -> dict[str, Any]:
    """解析媒体 m3u8，返回切片列表、每个切片对应的 key/iv、以及 discontinuity 紧邻的切片索引。"""
    media_seq = 0
    cur_key_url: str | None = None
    cur_iv: bytes | None = None
    cur_encrypted = False
    pending_discont = False

    segments: list[dict[str, Any]] = []
    discont_indices: list[int] = []
    discont_count = 0

    for raw_line in m3u8_text.splitlines():
        s = raw_line.strip()
        if not s:
            continue
        if s.startswith("#EXT-X-MEDIA-SEQUENCE:"):
            try:
                media_seq = int(s.split(":", 1)[1].strip())
            except ValueError:
                pass
        elif s.startswith("#EXT-X-KEY:"):
            m_method = re.search(r"METHOD=([^,\s]+)", s)
            method = m_method.group(1).strip('"').upper() if m_method else "NONE"
            if method == "NONE":
                cur_encrypted = False
                cur_key_url = None
                cur_iv = None
            else:
                cur_encrypted = True
                m_uri = re.search(r'URI="([^"]+)"', s)
                cur_key_url = urllib.parse.urljoin(base_url, m_uri.group(1)) if m_uri else None
                m_iv = re.search(r"IV=0x([0-9a-fA-F]+)", s)
                cur_iv = bytes.fromhex(m_iv.group(1).zfill(32)) if m_iv else None
        elif s.startswith("#EXT-X-DISCONTINUITY") and not s.startswith("#EXT-X-DISCONTINUITY-SEQUENCE"):
            discont_count += 1
            pending_discont = True
        elif not s.startswith("#"):
            idx = len(segments)
            seg_url = urllib.parse.urljoin(base_url, s)
            segments.append(
                {
                    "index": idx,
                    "seq": media_seq + idx,
                    "url": seg_url,
                    "encrypted": cur_encrypted,
                    "key_url": cur_key_url,
                    "iv": cur_iv,
                }
            )
            if pending_discont:
                discont_indices.append(idx)
                pending_discont = False

    hosts = sorted({urllib.parse.urlparse(seg["url"]).netloc for seg in segments[:80]})
    any_enc = any(seg["encrypted"] for seg in segments)
    return {
        "segments": segments,
        "segment_count": len(segments),
        "discontinuity_count": discont_count,
        "discont_indices": discont_indices,
        "encrypted": any_enc,
        "segment_hosts": hosts[:5],
    }


def inspect_m3u8(url: str, timeout: int = 7) -> dict[str, Any]:
    ssl_invalid = False
    try:
        raw, final_url = fetch_raw(url, timeout=timeout, max_bytes=512 * 1024, insecure=False)
    except urllib.error.URLError as e:
        if "CERTIFICATE_VERIFY_FAILED" in str(e):
            ssl_invalid = True
            try:
                raw, final_url = fetch_raw(url, timeout=timeout, max_bytes=512 * 1024, insecure=True)
            except Exception as e2:
                return {"ok": False, "ssl_invalid": True, "error": str(e2)[:140]}
        else:
            return {"ok": False, "ssl_invalid": False, "error": str(e)[:140]}
    except Exception as e:
        return {"ok": False, "ssl_invalid": False, "error": str(e)[:140]}

    text = raw.decode("utf-8", "ignore")
    if "#EXT-X-STREAM-INF:" in text:
        for line in text.splitlines():
            s = line.strip()
            if s and not s.startswith("#"):
                sub_url = urllib.parse.urljoin(final_url, s)
                try:
                    raw2, final_url = fetch_raw(sub_url, timeout=timeout, max_bytes=512 * 1024, insecure=ssl_invalid)
                    text = raw2.decode("utf-8", "ignore")
                except Exception as e:
                    return {"ok": False, "ssl_invalid": ssl_invalid, "error": f"variant: {e}"[:140]}
                break

    if "#EXTINF:" not in text:
        return {"ok": False, "ssl_invalid": ssl_invalid, "error": "not a valid media m3u8"}

    parsed = parse_media_m3u8(text, final_url)
    return {
        "ok": True,
        "ssl_invalid": ssl_invalid,
        "final_url": final_url,
        "discontinuity_count": parsed["discontinuity_count"],
        "segment_count": parsed["segment_count"],
        "encrypted": parsed["encrypted"],
        "segment_hosts": parsed["segment_hosts"],
        "_parsed": parsed,
    }


def decrypt_aes128(data: bytes, key: bytes, iv: bytes) -> bytes:
    if Cipher is None:
        raise RuntimeError("cryptography package not installed")
    cipher = Cipher(algorithms.AES(key), modes.CBC(iv))
    dec = cipher.decryptor()
    out = dec.update(data) + dec.finalize()
    if out and 1 <= out[-1] <= 16 and out.endswith(bytes([out[-1]]) * out[-1]):
        out = out[: -out[-1]]
    return out


def decode_frame_from_ts(ts_bytes: bytes):
    if cv2 is None or Image is None:
        return None
    sync = -1
    limit = min(len(ts_bytes) - 376, 65536)
    for i in range(max(0, limit)):
        if ts_bytes[i] == 0x47 and ts_bytes[i + 188] == 0x47 and ts_bytes[i + 376] == 0x47:
            sync = i
            break
    if sync > 0:
        ts_bytes = ts_bytes[sync:]
    with tempfile.NamedTemporaryFile(suffix=".ts", delete=False) as tf:
        tf.write(ts_bytes)
        tmp_path = tf.name
    try:
        cap = cv2.VideoCapture(tmp_path)
        frame = None
        for i in range(18):
            ok, f = cap.read()
            if ok and f is not None:
                frame = f
                if i >= 6:
                    break
        cap.release()
        if frame is None:
            return None
        rgb = cv2.cvtColor(frame, cv2.COLOR_BGR2RGB)
        return Image.fromarray(rgb)
    finally:
        try:
            os.remove(tmp_path)
        except OSError:
            pass


def fetch_and_decode_segment(seg: dict[str, Any], key_cache: dict[str, bytes], insecure: bool, timeout: int = 8):
    data, _ = fetch_raw(seg["url"], timeout=timeout, max_bytes=4 * 1024 * 1024, insecure=insecure)
    if seg["encrypted"]:
        kurl = seg["key_url"]
        if not kurl:
            raise RuntimeError("encrypted segment missing key URI")
        if kurl not in key_cache:
            kbytes, _ = fetch_raw(kurl, timeout=timeout, max_bytes=64, insecure=insecure)
            key_cache[kurl] = kbytes
        iv = seg["iv"] if seg["iv"] is not None else int(seg["seq"]).to_bytes(16, "big")
        data = decrypt_aes128(data, key_cache[kurl], iv)
    return decode_frame_from_ts(data)


def sample_provider_frames(pid: str, checks: list[dict[str, Any]], timeout: int = 8):
    """为单个第三方直连源抽 4 帧（15%、45%、75% 正片 + 1 个 discontinuity 紧邻切片）。"""
    good_checks = [c for c in checks if c.get("ok") and c.get("_parsed")]
    if not good_checks:
        return pid, None, []

    for check in good_checks:
        parsed = check["_parsed"]
        segs = parsed["segments"]
        n = len(segs)
        if n == 0:
            continue
        insecure = bool(check.get("ssl_invalid"))
        key_cache: dict[str, bytes] = {}

        targets: list[tuple[str, int]] = [
            ("INTRO", min(1, n - 1)),
            ("15%", min(max(2, int(n * 0.15)), n - 1)),
            ("45%", min(max(4, int(n * 0.45)), n - 1)),
        ]
        # 有 discontinuity 时第 4 格抓断点紧邻切片；无断点时抽 75% 正片
        d_idxs = parsed.get("discont_indices") or []
        if d_idxs:
            pick_d = d_idxs[min(len(d_idxs) // 2, len(d_idxs) - 1)] if len(d_idxs) > 4 else d_idxs[0]
            targets.append(("DISCONT", pick_d))
        else:
            targets.append(("75%", min(max(6, int(n * 0.75)), n - 1)))

        frames = []
        for tag, idx in targets:
            try:
                img = fetch_and_decode_segment(segs[idx], key_cache, insecure=insecure, timeout=timeout)
                if img is not None:
                    frames.append((tag, idx, img))
            except Exception as e:
                print(f"[warn] {pid} ({check['title']}) {tag} seg#{idx}: {str(e)[:80]}", flush=True)
        if frames:
            print(
                f"[frame] {pid:12s} | {check['label']:10s} | {len(frames)}/{len(targets)} frames | "
                f"discont={check['discontinuity_count']} enc={check['encrypted']} ssl_err={insecure}",
                flush=True,
            )
            return pid, check, frames
    return pid, good_checks[0], []


def make_grid(rows: list[tuple[str, str, dict[str, Any] | None, list]], out_path: str) -> None:
    assert Image is not None and ImageDraw is not None
    tw, th = 440, 248
    header_h = 26
    cols = 4
    w = cols * tw
    h = len(rows) * (th + header_h)
    canvas = Image.new("RGB", (w, h), (18, 18, 22))
    draw = ImageDraw.Draw(canvas)

    for r_idx, (pid, label, check, frames) in enumerate(rows):
        y0 = r_idx * (th + header_h)
        draw.rectangle([0, y0, w, y0 + header_h], fill=(34, 36, 48))
        if check:
            hdr = (
                f"{pid}  |  discont={check.get('discontinuity_count', '?')}  "
                f"enc={check.get('encrypted', False)}  ssl_err={check.get('ssl_invalid', False)}  "
                f"frames={len(frames)}"
            )
        else:
            hdr = f"{pid}  |  UNAVAILABLE"
        draw.text((10, y0 + 6), hdr, fill=(255, 226, 120))

        for c_idx in range(cols):
            x0 = c_idx * tw
            if c_idx < len(frames):
                tag, seg_i, img = frames[c_idx]
                resized = img.resize((tw, th), Image.Resampling.LANCZOS)
                canvas.paste(resized, (x0, y0 + header_h))
                badge = f"{tag} seg#{seg_i}"
                bg = (160, 30, 30) if tag == "DISCONT" else (0, 0, 0)
                draw.rectangle([x0 + 4, y0 + header_h + 4, x0 + 130, y0 + header_h + 22], fill=bg)
                draw.text((x0 + 8, y0 + header_h + 6), badge, fill=(255, 255, 255))
            else:
                msg = "NO DISCONT" if (c_idx == 3 and frames) else "NO FRAME"
                draw.text((x0 + 170, y0 + header_h + 115), msg, fill=(130, 130, 145))

    canvas.save(out_path)
    print(f"[grid] saved {out_path}", flush=True)


def collect_sample_cards(max_titles: int) -> list[tuple[str, str, str]]:
    cards: list[tuple[str, str, str]] = []
    seen: set[str] = set()

    def add_card(kind_hint: str, c: Any) -> None:
        if not isinstance(c, dict):
            return
        vid = c.get("variant_id") or c.get("selected_variant_id") or c.get("default_variant_id") or c.get("id")
        if vid and vid not in seen:
            seen.add(vid)
            cards.append((c.get("content_kind") or kind_hint, str(vid), str(c.get("title") or "")))

    try:
        home = signed_get("/v1/feed/home?scope=public&mode=preview&sections=8&cards=10")
        for sec in home.get("sections") or []:
            for c in (sec.get("cards") or [])[:5]:
                add_card(sec.get("id") or "home", c)
    except Exception as e:
        print(f"[warn] home feed failed: {e}", flush=True)

    for kind in ("movie", "series", "anime", "variety", "short_drama"):
        try:
            data = signed_get(f"/v1/browse/catalog?page=1&limit=8&kind={kind}")
            for c in (data.get("cards") or [])[:4]:
                add_card(kind, c)
        except Exception as e:
            print(f"[warn] browse {kind} failed: {e}", flush=True)

    return cards[:max_titles]


def resolve_title_lines(item: tuple[str, str, str]):
    kind, vid, title = item
    try:
        ep_data = signed_get(f"/v1/catalog/{urllib.parse.quote(vid)}/episodes?limit=2&offset=0&fallback=default")
        eps = ep_data.get("episodes") or []
        if not eps or not eps[0].get("token"):
            return None
        tok = eps[0]["token"]
        res = signed_get(f"/v1/playback/resolve/{urllib.parse.quote(tok)}?view=compact")
        lines = res.get("line_options") or res.get("lines") or []
        return kind, vid, title, lines
    except Exception as e:
        print(f"[warn] resolve {title}: {str(e)[:100]}", flush=True)
        return None


def run_builtin_audit(out_dir: str, go_bin: str) -> dict[str, Any]:
    print("[builtin] Checking built-in TVBox sources...", flush=True)
    try:
        proc = subprocess.run(
            [go_bin, "run", "./cmd/sourceaudit", "-out", out_dir],
            cwd=REPO_ROOT,
            check=False,
        )
    except FileNotFoundError as exc:
        raise RuntimeError(f"找不到 Go 命令 {go_bin!r}；请安装 Go 或使用 --skip-builtin") from exc
    if proc.returncode != 0:
        raise RuntimeError(f"内置源体检失败（退出码 {proc.returncode}）；可查看上方日志或使用 --skip-builtin")
    report_path = os.path.join(out_dir, "builtin-sources.json")
    with open(report_path, "r", encoding="utf-8") as f:
        return json.load(f)


def write_markdown_report(report: dict[str, Any], grid_files: list[str], out_path: str) -> None:
    lines = [
        "# 片源与广告抽检报告",
        "",
        f"- 抽样影片数：`{report['total_titles_resolved']}`",
        f"- 缺少官方线路的影片数：`{report['titles_without_official']}`",
        f"- 仅官方线路的影片数：`{report['titles_only_official']}`",
        f"- 官方线路数：`{sum(1 for p in report['provider_stats'] if p['resolve_required'])}`",
        f"- 第三方直连源数：`{sum(1 for p in report['provider_stats'] if not p['resolve_required'])}`",
        "",
    ]

    builtin = report.get("builtin_sources")
    if builtin:
        lines.extend(
            [
                "## 内置源体检",
                "",
                f"- 可用：`{builtin['available']}/{builtin['total']}`",
                f"- 疑似广告源：`{builtin['suspectedAds']}`",
                "",
                "| 源 | 状态 | 延迟 | 分类数 | 广告提示 | API |",
                "| --- | --- | ---: | ---: | --- | --- |",
            ]
        )
        for site in builtin.get("sites", []):
            status = "可用" if site.get("ok") else "失效"
            latency = f"{site.get('latencyMs', 0)} ms" if site.get("ok") else "-"
            hint = "疑似广告" if site.get("adSuspected") else "-"
            if site.get("adHint"):
                hint += f"：{site['adHint']}"
            lines.append(
                f"| {site.get('name', '')} (`{site.get('key', '')}`) | {status} | {latency} | "
                f"{site.get('categoryCount', 0)} | {hint} | `{site.get('api', '')}` |"
            )
        lines.append("")

    lines.extend(
        [
            "## 第三方直连源汇总",
        "",
        "| provider_id | 名称 | 覆盖片数 | 状态 | m3u8 断点数 | AES加密 | SSL异常 | 抽帧数 |",
        "| --- | --- | ---: | --- | --- | --- | --- | ---: |",
        ]
    )
    m3u8_map = report["direct_m3u8_checks"]
    frame_counts = report.get("frame_counts", {})
    for p in report["provider_stats"]:
        if p["resolve_required"]:
            continue
        pid = p["provider_id"]
        lbl = "/".join(p["labels"])
        checks = m3u8_map.get(pid, [])
        ok_checks = [c for c in checks if c.get("ok")]
        status = "可用" if ok_checks else "不可用"
        discs = ", ".join(str(c["discontinuity_count"]) if c.get("ok") else "ERR" for c in checks)
        enc = "是" if any(c.get("encrypted") for c in ok_checks) else "否"
        ssl_err = "是" if any(c.get("ssl_invalid") for c in checks) else "否"
        fc = frame_counts.get(pid, 0)
        lines.append(f"| `{pid}` | {lbl} | {p['count']} | {status} | {discs} | {enc} | {ssl_err} | {fc} |")

    if grid_files:
        lines.extend(["", "## 抽帧预览图", ""])
        for gf in grid_files:
            lines.append(f"- `{os.path.basename(gf)}`")

    with open(out_path, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def main() -> int:
    parser = argparse.ArgumentParser(description="懂片帝片源与广告/水印全量抽检工具")
    parser.add_argument("--titles", type=int, default=24, help="抽样影片数量上限（默认 24）")
    parser.add_argument(
        "--out",
        default=os.path.join("build.noindex", "dongpian-audit"),
        help="输出目录（默认 build.noindex/dongpian-audit）",
    )
    parser.add_argument("--providers", default="", help="仅抽检指定 provider_id（逗号分隔）")
    parser.add_argument("--samples-per-provider", type=int, default=2, help="每个直连源检查的样本片数（默认 2）")
    parser.add_argument("--no-frames", action="store_true", help="跳过视频抽帧，仅检查线路与 m3u8")
    parser.add_argument("--skip-builtin", action="store_true", help="跳过 CineFlow 内置源体检")
    parser.add_argument("--go-bin", default="go", help="运行内置源体检使用的 Go 命令（默认 go）")
    args = parser.parse_args()

    out_dir = os.path.abspath(args.out)
    os.makedirs(out_dir, exist_ok=True)
    filter_provs = {p.strip().lower() for p in args.providers.split(",") if p.strip()}

    builtin_report: dict[str, Any] | None = None
    if not args.skip_builtin:
        try:
            builtin_report = run_builtin_audit(out_dir, args.go_bin)
        except RuntimeError as exc:
            print(f"[error] {exc}", file=sys.stderr, flush=True)
            return 1

    print(f"[1/4] Collecting up to {args.titles} sample titles...", flush=True)
    cards = collect_sample_cards(args.titles)
    print(f"[2/4] Resolving {len(cards)} titles in parallel...", flush=True)

    provider_stats: dict[str, dict[str, Any]] = {}
    samples_by_provider: dict[str, list[dict[str, str]]] = {}
    titles_summary: list[dict[str, Any]] = []

    with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
        resolved_list = list(ex.map(resolve_title_lines, cards))

    for item in resolved_list:
        if not item:
            continue
        kind, vid, title, lines = item
        official_provs: list[str] = []
        direct_provs: list[str] = []
        for l in lines:
            pid = (l.get("provider_id") or "").strip() or "unknown"
            label = (l.get("label") or "").strip()
            url = (l.get("url") or "").strip()
            req_res = bool(l.get("resolve_required")) or url.startswith("resolve://")
            st = provider_stats.setdefault(
                pid,
                {
                    "provider_id": pid,
                    "labels": set(),
                    "resolve_required": req_res,
                    "count": 0,
                    "kinds": set(),
                },
            )
            st["count"] += 1
            if label:
                st["labels"].add(label)
            st["kinds"].add(kind)
            if req_res:
                official_provs.append(pid)
            else:
                direct_provs.append(pid)
                if url.startswith("http"):
                    samples_by_provider.setdefault(pid, []).append(
                        {"title": title, "kind": kind, "label": label, "url": url}
                    )
        titles_summary.append(
            {
                "kind": kind,
                "title": title,
                "official_count": len(official_provs),
                "direct_count": len(direct_provs),
                "official": sorted(set(official_provs)),
                "direct": sorted(set(direct_provs)),
            }
        )

    target_direct_pids = sorted(
        pid for pid in samples_by_provider if not filter_provs or pid.lower() in filter_provs
    )
    print(
        f"[3/4] Inspecting m3u8 for {len(target_direct_pids)} direct providers "
        f"(resolved {len(titles_summary)} titles)...",
        flush=True,
    )

    m3u8_tasks = []
    for pid in target_direct_pids:
        for s in samples_by_provider[pid][: args.samples_per_provider]:
            m3u8_tasks.append((pid, s))

    m3u8_report_internal: dict[str, list[dict[str, Any]]] = {}

    def _run_m3u8(t):
        pid, s = t
        info = inspect_m3u8(s["url"])
        return pid, {"title": s["title"], "label": s["label"], "url": s["url"], **info}

    with concurrent.futures.ThreadPoolExecutor(max_workers=10) as ex:
        for pid, res in ex.map(_run_m3u8, m3u8_tasks):
            m3u8_report_internal.setdefault(pid, []).append(res)

    frame_counts: dict[str, int] = {}
    grid_files: list[str] = []
    if not args.no_frames:
        if cv2 is None or Image is None:
            print("[warn] cv2 or Pillow not installed; skipping frame extraction.", flush=True)
        else:
            print(f"[4/4] Extracting frames for all {len(target_direct_pids)} direct providers...", flush=True)
            frame_rows: dict[str, tuple[str, str, dict[str, Any] | None, list]] = {}
            with concurrent.futures.ThreadPoolExecutor(max_workers=6) as ex:
                futs = {
                    ex.submit(sample_provider_frames, pid, m3u8_report_internal.get(pid, [])): pid
                    for pid in target_direct_pids
                }
                for f in concurrent.futures.as_completed(futs):
                    pid, used_check, frames = f.result()
                    lbl = "/".join(sorted(provider_stats[pid]["labels"])) if pid in provider_stats else pid
                    frame_counts[pid] = len(frames)
                    frame_rows[pid] = (pid, lbl, used_check, frames)

            # 只对至少有可用 m3u8 的站点拼图（不可用的在表格里已标出）
            avail_rows = [frame_rows[pid] for pid in target_direct_pids if frame_rows[pid][2] is not None]
            for i in range(0, len(avail_rows), 4):
                chunk = avail_rows[i : i + 4]
                gf = os.path.join(out_dir, f"grid_{i // 4 + 1:02d}.png")
                make_grid(chunk, gf)
                grid_files.append(gf)

    # 剥离内部 _parsed 字段再落盘 JSON
    m3u8_clean: dict[str, list[dict[str, Any]]] = {}
    for pid, clist in m3u8_report_internal.items():
        m3u8_clean[pid] = [{k: v for k, v in c.items() if not k.startswith("_")} for c in clist]

    stats_out = []
    for pid, st in sorted(provider_stats.items(), key=lambda kv: (-kv[1]["count"], kv[0])):
        stats_out.append(
            {
                "provider_id": pid,
                "resolve_required": st["resolve_required"],
                "count": st["count"],
                "labels": sorted(st["labels"]),
                "kinds": sorted(st["kinds"]),
            }
        )

    report = {
        "generated_at": time.strftime("%Y-%m-%d %H:%M:%S"),
        "total_titles_resolved": len(titles_summary),
        "titles_without_official": sum(1 for t in titles_summary if t["official_count"] == 0),
        "titles_only_official": sum(
            1 for t in titles_summary if t["direct_count"] == 0 and t["official_count"] > 0
        ),
        "provider_stats": stats_out,
        "frame_counts": frame_counts,
        "titles": titles_summary,
        "direct_m3u8_checks": m3u8_clean,
    }
    if builtin_report is not None:
        report["builtin_sources"] = builtin_report

    json_path = os.path.join(out_dir, "report.json")
    md_path = os.path.join(out_dir, "report.md")
    with open(json_path, "w", encoding="utf-8") as f:
        json.dump(report, f, ensure_ascii=False, indent=2)
    write_markdown_report(report, grid_files, md_path)

    print(f"\nDone! Report: {md_path} ({len(grid_files)} grids)", flush=True)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
