#!/usr/bin/python3
"""Synthetic CLI responses. Invoked via a temporary per-provider symlink."""

import json
import os
import sys

name = os.path.basename(sys.argv[0])
if name == "agy":
    bucket = {"id": "gemini-5h", "window": "5h", "remaining_fraction": 0.5}
    group = {"name": "Gemini Models", "buckets": [bucket]}
    print(
        json.dumps(
            {
                "status": "SUCCESS",
                "command": {"name": "usage", "data": {"groups": [group]}},
            }
        )
    )
    sys.exit()

for line in sys.stdin:
    req = json.loads(line)
    if name == "codex":
        if "id" not in req:
            continue
        results = {
            "initialize": {"userAgent": "codex/fixture"},
            "account/read": {
                "account": {"type": "chatgpt"},
                "requiresOpenaiAuth": True,
            },
            "account/rateLimits/read": {
                "rateLimits": {
                    "limitId": "codex",
                    "primary": {"usedPercent": 50, "windowDurationMins": 300},
                }
            },
        }
        method = req["method"]
        print(json.dumps({"id": req["id"], "result": results[method]}), flush=True)
        if method == "account/rateLimits/read":
            break
    elif name == "claude":
        init = req["request"]["subtype"] == "initialize"
        result = (
            {"account": {"email": "test@example.invalid"}}
            if init
            else {
                "rate_limits_available": True,
                "rate_limits": {"five_hour": {"utilization": 50}},
            }
        )
        print(
            json.dumps(
                {
                    "type": "control_response",
                    "response": {
                        "subtype": "success",
                        "request_id": req["request_id"],
                        "response": result,
                    },
                }
            ),
            flush=True,
        )
        if not init:
            break
