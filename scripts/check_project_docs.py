"""Check local Markdown links, Schema refs and sample semantics.

Uses only the Python standard library. This is not a full JSON Schema
2020-12 validator, application test or visual verification.
"""
from __future__ import annotations

import json
import math
import re
import sys
from pathlib import Path
from urllib.parse import unquote

ROOT = Path(__file__).resolve().parents[1]
errors: list[str] = []


def require(condition: bool, message: str) -> None:
    if not condition:
        errors.append(message)


def load_json(path: Path) -> dict:
    return json.loads(path.read_text(encoding="utf-8"))


def walk(value):
    yield value
    if isinstance(value, dict):
        for child in value.values():
            yield from walk(child)
    elif isinstance(value, list):
        for child in value:
            yield from walk(child)


def check_declared_fields(data: dict, definition: dict, label: str) -> None:
    required = set(definition.get("required", []))
    require(required <= data.keys(), f"{label}: missing fields {required - data.keys()}")
    if definition.get("additionalProperties") is False:
        allowed = set(definition.get("properties", {}))
        require(data.keys() <= allowed, f"{label}: unexpected fields {data.keys() - allowed}")


def main() -> int:
    documents = [ROOT / "README.md", ROOT / "AGENTS.md", *sorted((ROOT / "docs").glob("*.md"))]
    link_count = 0
    for path in documents:
        content = path.read_text(encoding="utf-8")
        require("\ufffd" not in content, f"{path.name}: replacement character")
        require("TODO" not in content and "TBD" not in content, f"{path.name}: placeholder left")
        fence = chr(96) * 3
        require(sum(line.startswith(fence) for line in content.splitlines()) % 2 == 0, f"{path.name}: unclosed fence")
        for match in re.finditer(r"!?\[[^\]\n]*\]\(([^)\n]+)\)", content):
            target = match.group(1).strip("<>")
            if re.match(r"^[a-z]+://", target) or target.startswith("#"):
                continue
            relative = unquote(target.split("#", 1)[0])
            link_count += 1
            require((path.parent / relative).exists(), f"{path.name}: broken link {target}")

    schema = load_json(ROOT / "schemas/deck.schema.json")
    deck = load_json(ROOT / "examples/decks/minimal.deck.json")
    for item in walk(schema):
        if isinstance(item, dict) and "$ref" in item:
            ref = item["$ref"]
            require(ref.startswith("#/"), f"Schema external reference not checked: {ref}")
            current = schema
            try:
                for segment in ref[2:].split("/"):
                    current = current[segment.replace("~1", "/").replace("~0", "~")]
            except (KeyError, TypeError):
                errors.append(f"Schema unresolved ref: {ref}")

    check_declared_fields(deck, schema, "deck")
    defs = schema["$defs"]
    require(deck["schemaVersion"] == schema["properties"]["schemaVersion"]["const"], "Schema/example version mismatch")
    for field in ("canvas", "theme", "frame"):
        check_declared_fields(deck[field], defs[field], field)
    canvas = deck["canvas"]
    width, height = canvas["widthPx"], canvas["heightPx"]
    require(math.isclose(width / height, canvas["widthIn"] / canvas["heightIn"], rel_tol=1e-8), "Canvas aspect mismatch")
    header, footer = deck["frame"]["headerHeightPx"], deck["frame"]["footerHeightPx"]
    require(0 <= header + footer < height, "Frame leaves no content region")
    assets = {asset["id"] for asset in deck["assets"]}
    require(len(assets) == len(deck["assets"]), "Duplicate asset IDs")
    for asset in deck["assets"]:
        check_declared_fields(asset, defs["asset"], asset["id"])
        require(asset["sha256"] in asset["path"], f"Asset digest/path mismatch: {asset['id']}")

    slide_ids: set[str] = set()
    node_count = 0
    allowed_types = set(defs["nodeBase"]["properties"]["type"]["enum"])
    for slide in deck["slides"]:
        check_declared_fields(slide, defs["slide"], slide["id"])
        require(slide["id"] not in slide_ids, f"Duplicate slide: {slide['id']}")
        slide_ids.add(slide["id"])
        if "referenceImageAssetId" in slide:
            require(slide["referenceImageAssetId"] in assets, "Unknown reference image")
        node_ids: set[str] = set()
        for node in slide["nodes"]:
            node_count += 1
            label = f"{slide['id']}/{node['id']}"
            require(node["id"] not in node_ids, f"Duplicate node: {label}")
            node_ids.add(node["id"])
            require(node["type"] in allowed_types, f"Unknown type: {label}")
            variant = defs[f"{node['type']}Node"]
            check_declared_fields(node, defs["nodeBase"], label)
            check_declared_fields(node, variant, label)
            allowed = set(defs["nodeBase"]["properties"]) | set(variant["properties"])
            require(node.keys() <= allowed, f"Unexpected node fields: {label}")
            box = node["box"]
            check_declared_fields(box, defs["box"], label + "/box")
            require(box["w"] > 0 and box["h"] > 0, f"Nonpositive geometry: {label}")
            require(0 <= box["x"] and box["x"] + box["w"] <= width, f"Horizontal overflow: {label}")
            require(header <= box["y"] and box["y"] + box["h"] <= height - footer, f"Content/frame overflow: {label}")
            if node["type"] == "text":
                check_declared_fields(node["style"], defs["textStyle"], label + "/style")
                require(node["style"]["fontSizePt"] > 0, f"Invalid font: {label}")
            elif node["type"] == "table":
                require(all(len(row) == len(node["columns"]) for row in node["rows"]), f"Ragged table: {label}")
                require(math.isclose(sum(node["columns"]), box["w"]), f"Table widths mismatch: {label}")
            elif node["type"] == "chart":
                require(all(len(series["values"]) == len(node["categories"]) for series in node["series"]), f"Chart data mismatch: {label}")
            elif node["type"] == "image":
                require(node["assetId"] in assets, f"Unknown image asset: {label}")
                if "crop" in node:
                    crop = node["crop"]
                    require(crop["x"] + crop["w"] <= 1 and crop["y"] + crop["h"] <= 1, f"Invalid image crop: {label}")

    requirement_text = (ROOT / "docs/02-requirements.md").read_text(encoding="utf-8")
    requirements = set(re.findall(r"FR-\d{3}", requirement_text))
    require(requirements == {f"FR-{index:03d}" for index in range(1, 26)}, "Requirement IDs missing")
    task_text = (ROOT / "docs/10-task-backlog.md").read_text(encoding="utf-8")
    require(set(re.findall(r"FR-\d{3}", task_text)) == requirements, "Requirement/task traceability incomplete")
    task_ids = re.findall(r"\| \[ \] ([A-Z]\d{2}) \|", task_text)
    require(len(task_ids) == len(set(task_ids)), "Duplicate task IDs")

    if errors:
        for error in errors:
            print("ERROR:", error)
        return 1
    print(f"PASS: {len(documents)} Markdown files; {link_count} local links; Schema refs; "
          f"{len(slide_ids)} slides/{node_count} nodes; {len(requirements)} requirements; {len(task_ids)} unique tasks.")
    print("Scope: documentation and sample semantics only; full JSON Schema, app and rendering are not tested.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
