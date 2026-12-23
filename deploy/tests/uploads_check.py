#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
"""Checks the public upload route against a running stack (Caddy + MinIO).

It signs URLs the way the API does and proves that only a signed PUT of the agreed object works.
Used by .github/workflows/server-stack.yml with throwaway keys; never point it at the real server.

Environment: ROVO_S3_ACCESS_KEY, ROVO_S3_SECRET_KEY, ROVO_S3_REGION (ap-south-1),
ROVO_DOMAIN (rovo.localhost), ROVO_SITE_SCHEME (http), CHECK_PORT (80 or 443),
CHECK_CONNECT (127.0.0.1).
"""

import datetime
import hashlib
import hmac
import http.client
import os
import ssl
import sys
import urllib.parse

ACCESS = os.environ["ROVO_S3_ACCESS_KEY"]
SECRET = os.environ["ROVO_S3_SECRET_KEY"]
REGION = os.environ.get("ROVO_S3_REGION", "ap-south-1")
DOMAIN = os.environ.get("ROVO_DOMAIN", "rovo.localhost")
SCHEME = os.environ.get("ROVO_SITE_SCHEME", "http")
DEFAULT_PORT = {"http": 80, "https": 443}[SCHEME]
PORT = int(os.environ.get("CHECK_PORT", DEFAULT_PORT))
CONNECT = os.environ.get("CHECK_CONNECT", "127.0.0.1")
SUFFIX = "" if PORT == DEFAULT_PORT else f":{PORT}"
RESTAURANT = f"{SCHEME}://restaurant.{DOMAIN}{SUFFIX}"
BODY = b"\xff\xd8\xff\xe0 not really a photo"

REFUSED = 0  # the connection was closed before the whole body was read

failures = 0


def check(label, ok, detail=""):
    global failures
    if not ok:
        failures += 1
    print(f"{'ok  ' if ok else 'FAIL'} {label}{'' if ok else f' ({detail})'}")


class PinnedTLS(http.client.HTTPSConnection):
    """Connects to CONNECT but asks for (SNI) the real host. The test CA is not trusted here."""

    def connect(self):
        self.sock = self._create_connection((CONNECT, PORT), self.timeout)
        ctx = ssl.create_default_context()
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
        self.sock = ctx.wrap_socket(self.sock, server_hostname=self.host)


def request(method, host, target, body=None, headers=None):
    if SCHEME == "https":
        conn = PinnedTLS(f"{host}.{DOMAIN}", PORT, timeout=20)
    else:
        conn = http.client.HTTPConnection(CONNECT, PORT, timeout=20)
    try:
        conn.putrequest(method, target, skip_host=True)
        conn.putheader("Host", f"{host}.{DOMAIN}{SUFFIX}")
        sent = dict(headers or {})
        if body is not None:
            sent.setdefault("Content-Length", str(len(body)))
        for k, v in sent.items():
            conn.putheader(k, v)
        conn.endheaders()
        if body is not None:
            try:
                conn.send(body)
            except OSError:
                pass  # refused early; the answer is still readable
        try:
            res = conn.getresponse()
        except (ConnectionError, ssl.SSLError):
            return REFUSED, {}, b""
        return res.status, {k.lower(): v for k, v in res.getheaders()}, res.read()
    finally:
        conn.close()


def sign(method, path, size=None, ctype=None, expires=300):
    now = datetime.datetime.now(datetime.timezone.utc)
    stamp, day = now.strftime("%Y%m%dT%H%M%SZ"), now.strftime("%Y%m%d")
    scope = f"{day}/{REGION}/s3/aws4_request"
    headers = {"host": f"uploads.{DOMAIN}{SUFFIX}"}
    if size is not None:
        headers["content-length"] = str(size)
    if ctype is not None:
        headers["content-type"] = ctype
    names = ";".join(sorted(headers))
    query = urllib.parse.urlencode(sorted({
        "X-Amz-Algorithm": "AWS4-HMAC-SHA256", "X-Amz-Credential": f"{ACCESS}/{scope}",
        "X-Amz-Date": stamp, "X-Amz-Expires": str(expires), "X-Amz-SignedHeaders": names,
    }.items()), quote_via=urllib.parse.quote, safe="")
    canonical = "\n".join([method, urllib.parse.quote(path), query,
                           "".join(f"{k}:{headers[k]}\n" for k in sorted(headers)), names, "UNSIGNED-PAYLOAD"])
    key = f"AWS4{SECRET}".encode()
    for part in (day, REGION, "s3", "aws4_request"):
        key = hmac.new(key, part.encode(), hashlib.sha256).digest()
    to_sign = "\n".join(["AWS4-HMAC-SHA256", stamp, scope, hashlib.sha256(canonical.encode()).hexdigest()])
    return f"{path}?{query}&X-Amz-Signature={hmac.new(key, to_sign.encode(), hashlib.sha256).hexdigest()}"


def put(path, body=BODY, ctype="image/jpeg", extra=None):
    headers = {"Content-Type": ctype, "Origin": RESTAURANT, **(extra or {})}
    return request("PUT", "uploads", sign("PUT", path, len(body), "image/jpeg"), body, headers)


# A photo upload, end to end.
status, headers, body = put("/media/check/photo.jpg")
check("signed PUT to media works", status == 200, f"{status} {body[:200]}")
check("the uploading app may read the answer", headers.get("access-control-allow-origin") == RESTAURANT, headers)
status, _, body = request("GET", "app", "/media/check/photo.jpg")
check("the photo is public at /media", status == 200 and body == BODY, status)
status, _, _ = request("GET", "app", "/media/?list-type=2")
check("media cannot be listed", status == 404, status)

# KYC: upload works, nothing can be read back.
KYC = "/kyc/staging/check.jpg"
status, _, body = put(KYC)
check("signed PUT to KYC staging works", status == 200, f"{status} {body[:200]}")
for host in ("uploads", "app", "restaurant", "rider", "admin", "api"):
    status, _, body = request("GET", host, KYC)
    check(f"{host}: KYC object is not readable", BODY not in body and b"ListBucket" not in body, status)
status, _, body = request("GET", "uploads", sign("GET", KYC))
check("uploads: even a signed GET is refused", status == 404, status)

# Everything else on the uploads host.
status, _, _ = request("PUT", "uploads", "/media/check/unsigned.jpg", BODY, {"Content-Type": "image/jpeg"})
check("unsigned PUT is refused", status == 404, status)
target = sign("PUT", "/media/check/a.jpg", len(BODY), "image/jpeg").replace("/media/check/a.jpg", "/media/check/b.jpg")
status, _, _ = request("PUT", "uploads", target, BODY, {"Content-Type": "image/jpeg"})
check("a signature is good for its own object only", status == 403, status)
status, _, _ = put("/media/check/type.html", ctype="text/html")
check("a different content type is refused", status == 403, status)
status, _, _ = put("/kyc/2027/01/check.jpg")
check("checked KYC copies cannot be written from outside", status == 404, status)
status, _, _ = put("/media/check/big.jpg", body=b"x" * (7 << 20))
check("a file over 6 MiB is refused", status in (413, REFUSED), status)
status, _, _ = request("GET", "app", "/media/check/big.jpg")
check("and is not stored", status == 404, status)
status, _, _ = put("/media/check/copy.jpg", extra={"x-amz-copy-source": KYC})
status, _, body = request("GET", "app", "/media/check/copy.jpg")
check("x-amz-copy-source is ignored", b"CopyObjectResult" not in body and status == 200, status)
for method, path in (("GET", "/"), ("GET", "/minio/health/live"), ("GET", "/minio/admin/v3/info"),
                     ("GET", "/media/?policy"), ("POST", "/media/?delete"), ("DELETE", "/media/check/photo.jpg"),
                     ("GET", "/login"), ("PUT", "/kyc?policy")):
    status, _, _ = request(method, "uploads", path)
    check(f"uploads: {method} {path} is refused", status == 404, status)

# CORS answers.
ask = {"Access-Control-Request-Method": "PUT", "Access-Control-Request-Headers": "content-type"}
status, headers, _ = request("OPTIONS", "uploads", "/media/check/photo.jpg", headers={"Origin": RESTAURANT, **ask})
check("preflight from the restaurant app", status == 204 and headers.get("access-control-allow-origin") == RESTAURANT
      and "PUT" in headers.get("access-control-allow-methods", ""), f"{status} {headers}")
for origin in ("https://evil.example", f"{SCHEME}://app.{DOMAIN}{SUFFIX}", f"{RESTAURANT}.evil.example",
               f"{SCHEME}://restaurant.{DOMAIN}:80.evil.example", "null"):
    _, headers, _ = request("OPTIONS", "uploads", "/media/check/photo.jpg", headers={"Origin": origin, **ask})
    check(f"no CORS for {origin}", "access-control-allow-origin" not in headers, headers)

# The app may talk to the uploads host, the admin app may not.
for host, want in (("restaurant", True), ("rider", True), ("app", False), ("admin", False)):
    _, headers, _ = request("GET", host, "/")
    csp = headers.get("content-security-policy", "")
    connect = next((d for d in csp.split(";") if d.strip().startswith("connect-src")), "")
    check(f"{host}: CSP {'allows' if want else 'does not allow'} the uploads origin",
          (f"{SCHEME}://uploads.{DOMAIN}{SUFFIX}" in connect.split()) == want, connect)

print(f"{failures} failed" if failures else "all upload checks passed")
sys.exit(1 if failures else 0)
