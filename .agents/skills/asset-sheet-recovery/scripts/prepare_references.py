"""Prepare ordered GPT Image references within the current upload limits."""
from __future__ import annotations

import argparse
import hashlib
import json
import math
import re
from pathlib import Path

from PIL import Image, ImageOps


MAX_REFERENCE_IMAGES = 4
MAX_PIXELS_PER_IMAGE = 40_000


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as stream:
        for chunk in iter(lambda: stream.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest()


def bounded_size(width: int, height: int) -> tuple[int, int]:
    if width * height <= MAX_PIXELS_PER_IMAGE:
        return width, height

    scale = math.sqrt(MAX_PIXELS_PER_IMAGE / (width * height))
    new_width = max(1, int(width * scale))
    new_height = max(1, int(height * scale))

    # Flooring both scaled dimensions keeps the product within the limit.
    # If an extreme aspect ratio hit the minimum dimension of 1, clamp the
    # other dimension directly so that the pixel-area invariant still holds.
    if new_width == 1 and new_height > MAX_PIXELS_PER_IMAGE:
        new_height = MAX_PIXELS_PER_IMAGE
    if new_height == 1 and new_width > MAX_PIXELS_PER_IMAGE:
        new_width = MAX_PIXELS_PER_IMAGE

    if new_width * new_height > MAX_PIXELS_PER_IMAGE:
        raise ValueError("could not resize image within the pixel limit")
    return new_width, new_height


def safe_stem(path: Path) -> str:
    stem = re.sub(r"[^a-z0-9]+", "-", path.stem.lower()).strip("-")
    if not stem:
        raise ValueError("input filename must contain letters or digits: " + path.name)
    return stem


def prepare(images: list[Path], output: Path) -> dict:
    if not 1 <= len(images) <= MAX_REFERENCE_IMAGES:
        raise ValueError(f"provide 1 to {MAX_REFERENCE_IMAGES} reference images per request")
    if output.exists():
        raise ValueError("output directory already exists: " + str(output))

    names = [safe_stem(path) for path in images]
    if len(set(names)) != len(names):
        raise ValueError("input filenames produce duplicate output names")
    for path in images:
        if not path.is_file():
            raise ValueError("input image does not exist: " + str(path))

    output.mkdir(parents=True)
    records = []
    for index, (path, name) in enumerate(zip(images, names), start=1):
        with Image.open(path) as opened:
            source = ImageOps.exif_transpose(opened)
            source.load()
            original_size = list(source.size)
            target_size = bounded_size(*source.size)

            has_alpha = "A" in source.getbands() or "transparency" in source.info
            image = source.convert("RGBA" if has_alpha else "RGB")
            if target_size != original_size:
                image = image.resize(target_size, Image.Resampling.LANCZOS)

            destination = output / f"{index:02d}-{name}.png"
            image.save(destination, format="PNG", optimize=True)

        records.append({
            "order": index,
            "sourcePath": str(path.resolve()),
            "sourceSHA256": sha256(path),
            "sourceSizePx": original_size,
            "referencePath": str(destination.resolve()),
            "referenceSizePx": list(target_size),
            "pixelCount": target_size[0] * target_size[1],
            "resized": target_size != tuple(original_size),
            "referenceSHA256": sha256(destination),
        })

    manifest = {
        "maxReferencesPerRequest": MAX_REFERENCE_IMAGES,
        "maxPixelsPerReference": MAX_PIXELS_PER_IMAGE,
        "pixelCountDefinition": "width * height",
        "references": records,
    }
    (output / "manifest.json").write_text(
        json.dumps(manifest, ensure_ascii=False, indent=2), encoding="utf-8"
    )
    return manifest


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    parser.add_argument("images", nargs="+", type=Path)
    args = parser.parse_args()

    try:
        manifest = prepare(args.images, args.out)
    except (OSError, ValueError) as error:
        parser.exit(2, str(error) + "\n")

    print(json.dumps({
        "referenceCount": len(manifest["references"]),
        "maxReferencesPerRequest": manifest["maxReferencesPerRequest"],
        "maxPixelsPerReference": manifest["maxPixelsPerReference"],
        "manifest": str(args.out / "manifest.json"),
        "references": [entry["referencePath"] for entry in manifest["references"]],
    }, ensure_ascii=False))


if __name__ == "__main__":
    main()
