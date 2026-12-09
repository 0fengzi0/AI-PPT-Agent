"""Split a visually reviewed asset sheet using explicit pixel boxes."""
from __future__ import annotations

import argparse
import hashlib
import json
import re
from pathlib import Path

from PIL import Image


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def split_sheet(sheet_path: Path, map_path: Path, output_path: Path) -> dict:
    crop_map = json.loads(map_path.read_text(encoding="utf-8"))

    with Image.open(sheet_path) as source:
        sheet = source.convert("RGBA")

    width, height = sheet.size
    if crop_map.get("sheetSizePx") != [width, height]:
        raise ValueError("sheetSizePx must match the actual image dimensions")

    assets = crop_map.get("assets")
    if not isinstance(assets, list) or not assets:
        raise ValueError("assets must be a non-empty list")

    checked = []
    seen_ids = set()
    for asset in assets:
        asset_id = asset.get("id", "")
        if not isinstance(asset_id, str) or not re.fullmatch(r"[a-z0-9]+(?:-[a-z0-9]+)*", asset_id):
            raise ValueError("asset IDs must be lowercase filename-safe identifiers")
        if asset_id in seen_ids:
            raise ValueError("duplicate asset ID: " + asset_id)
        seen_ids.add(asset_id)

        box = asset.get("boxPx")
        if not isinstance(box, list) or len(box) != 4 or any(type(value) is not int for value in box):
            raise ValueError("boxPx must contain four integer pixel coordinates")
        left, top, right, bottom = box
        if not (0 <= left < right <= width and 0 <= top < bottom <= height):
            raise ValueError("crop rectangle is outside the image: " + asset_id)

        for other_id, other in checked:
            other_left, other_top, other_right, other_bottom = other
            overlaps = (
                max(left, other_left) < min(right, other_right)
                and max(top, other_top) < min(bottom, other_bottom)
            )
            if overlaps:
                raise ValueError("crop rectangles overlap: " + asset_id + " and " + other_id)

        checked.append((asset_id, box))

    if output_path.exists():
        raise ValueError("output directory already exists: " + str(output_path))

    output_path.mkdir(parents=True)
    result = {
        "sheetSHA256": sha256(sheet_path),
        "mapSHA256": sha256(map_path),
        "sheetSizePx": [width, height],
        "backgroundPreserved": True,
        "visualReview": "unchecked",
        "assets": [],
    }

    for asset_id, box in checked:
        left, top, right, bottom = box
        image = sheet.crop(tuple(box))
        path = output_path / (asset_id + ".png")
        image.save(path)
        result["assets"].append({
            "id": asset_id,
            "path": path.name,
            "boxPx": box,
            "cropNormalized": {
                "x": left / width,
                "y": top / height,
                "w": (right - left) / width,
                "h": (bottom - top) / height,
            },
            "sizePx": list(image.size),
            "alphaExtrema": list(image.getchannel("A").getextrema()),
            "sha256": sha256(path),
        })

    manifest_path = output_path / "manifest.json"
    manifest_path.write_text(json.dumps(result, ensure_ascii=False, indent=2), encoding="utf-8")
    return result


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sheet", type=Path, required=True)
    parser.add_argument("--map", type=Path, required=True)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args()

    try:
        result = split_sheet(args.sheet, args.map, args.out)
    except (ValueError, OSError, TypeError, KeyError, AttributeError) as error:
        parser.exit(2, str(error) + "\n")

    print(json.dumps({
        "assetCount": len(result["assets"]),
        "output": str(args.out),
        "visualReview": result["visualReview"],
    }))


if __name__ == "__main__":
    main()
