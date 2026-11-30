"""Offline contract experiment; no model, authorization service or Aura runtime adapter.

The runtime receipt is TRUSTED INPUT in this experiment. A production caller must build
it server-side from the authorized loader and outbound provider request, never from
model output or tool arguments. Passing this reducer is not proof of visual accuracy.
"""

import hashlib
import json


def requirements_hash(requirements):
    return hashlib.sha256(json.dumps(
        requirements, sort_keys=True, separators=(",", ":"), ensure_ascii=False,
    ).encode()).hexdigest()


def verdict(requirements, asset_hash, receipt, response):
    """Reduce per-requirement observations only after complete visual-delivery evidence."""
    def unknown(reason):
        return {"status": "UNVERIFIED", "reason": reason}

    if (not isinstance(requirements, dict) or not requirements
            or any(not isinstance(k, str) or not k.strip()
                   or not isinstance(v, str) or not v.strip()
                   for k, v in requirements.items())):
        return unknown("invalid_requirements")
    if (not isinstance(asset_hash, str) or len(asset_hash) != 64
            or any(c not in "0123456789abcdef" for c in asset_hash)):
        return unknown("invalid_asset_hash")
    if not isinstance(receipt, dict):
        return unknown("missing_runtime_receipt")
    for flag in ("authorized", "image_capable", "image_sent", "completed"):
        if receipt.get(flag) is not True:
            return unknown("runtime_" + flag)
    if receipt.get("fallback") is not False:
        return unknown("fallback_not_excluded")
    if (receipt.get("asset_sha256") != asset_hash
            or receipt.get("requirements_sha256") != requirements_hash(requirements)):
        return unknown("stale_evidence")
    for key in ("run_id", "model", "provider", "payload_sha256"):
        if not isinstance(receipt.get(key), str) or not receipt[key].strip():
            return unknown("missing_" + key)
    payload_hash = receipt["payload_sha256"]
    if len(payload_hash) != 64 or any(c not in "0123456789abcdef" for c in payload_hash):
        return unknown("invalid_payload_hash")
    if not isinstance(response, dict) or set(response) != {"observations"}:
        return unknown("invalid_response")
    observations = response["observations"]
    if not isinstance(observations, list) or len(observations) != len(requirements):
        return unknown("incomplete_observations")
    seen, states = set(), []
    for item in observations:
        if not isinstance(item, dict) or set(item) != {"id", "state", "evidence"}:
            return unknown("invalid_observation")
        key, state, evidence = item["id"], item["state"], item["evidence"]
        if not isinstance(key, str) or key not in requirements or key in seen:
            return unknown("invalid_requirement_id")
        if state not in ("SUPPORTED", "CONTRADICTED", "UNCERTAIN"):
            return unknown("invalid_observation_state")
        if not isinstance(evidence, str) or not evidence.strip() or len(evidence) > 2000:
            return unknown("invalid_evidence")
        seen.add(key)
        states.append(state)
    if "CONTRADICTED" in states:
        return {"status": "FAIL", "reason": "required_content_contradicted"}
    if "UNCERTAIN" in states:
        return unknown("insufficient_visual_evidence")
    return {"status": "PASS", "reason": "all_requirements_supported"}


def score(expected, results):
    """Count abstentions and unsafe approvals; reject missing or duplicate case IDs."""
    labels = ("PASS", "FAIL", "UNVERIFIED")
    if not expected or any(label not in labels for label in expected.values()):
        raise ValueError("invalid expected labels")
    by_id = {}
    for row in results:
        if row["id"] in by_id or row["status"] not in labels:
            raise ValueError("duplicate result or invalid status")
        by_id[row["id"]] = row["status"]
    if set(by_id) != set(expected):
        raise ValueError("results must cover exactly the case set")
    matrix = {truth: {predicted: 0 for predicted in labels} for truth in labels}
    for key, truth in expected.items():
        matrix[truth][by_id[key]] += 1
    return {
        "cases": len(expected), "confusion": matrix,
        "unsafe_passes": matrix["FAIL"]["PASS"] + matrix["UNVERIFIED"]["PASS"],
        "false_rejections": matrix["PASS"]["FAIL"],
        "abstentions": sum(matrix[label]["UNVERIFIED"] for label in labels),
        "correct": sum(matrix[label][label] for label in labels),
        "live_accuracy_verified": False,
    }
