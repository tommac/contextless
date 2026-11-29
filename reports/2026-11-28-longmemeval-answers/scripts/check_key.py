#!/usr/bin/env python3
"""Is the judge's key accepted, and is gpt-4o-2024-08-06 served? A metadata
request only: no tokens are charged and the key is never printed."""
import json
import sys
import urllib.error
import urllib.request

sys.path.insert(0, __file__.rsplit("/", 1)[0])
from judge import MODEL, api_key  # noqa: E402

k = api_key()
if not k:
    sys.exit("no key found in ~/.contextless/openai.key or OPENAI_API_KEY")
req = urllib.request.Request("https://api.openai.com/v1/models/" + MODEL, headers={"Authorization": "Bearer " + k})
try:
    with urllib.request.urlopen(req, timeout=30) as r:
        print("key accepted;", json.load(r).get("id"), "is available")
except urllib.error.HTTPError as e:
    print("refused: HTTP", e.code, "(the response body is not printed, because it can echo part of the key)")
