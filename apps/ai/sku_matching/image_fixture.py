"""Self-authored geometric views, never derived from restricted photographs."""
import argparse
import copy
import json
from pathlib import Path

from PIL import Image, ImageDraw

from .artifacts import check_output
from .pair_models import write_json


def create(out):
    out = check_output(out, False)
    out.mkdir(parents=True)
    (out/"images").mkdir()
    catalog = json.loads(Path(__file__).with_name("fixtures").joinpath("catalog.json").read_text(encoding="utf-8"))
    for i, product in enumerate(catalog):
        product["source"] = "synthetic self-authored geometric multi-view fixture AI03-06; CC0"
        product["images"] = []
        for view in (0, 1):
            image = Image.new("RGB", (256, 256), (239, 235, 227))
            draw = ImageDraw.Draw(image)
            color = ((i*53+37) % 210, (i*79+71) % 210, (i*97+29) % 210)
            points = [(50+view*24, 44), (186-view*8, 44+view*18), (207-view*16, 204), (36+view*38, 204-view*8)]
            draw.polygon(points, fill=color, outline=(10, 10, 10))
            # Family-dependent design is visual content, not printed identifiers/text.
            for k in range(i % 7+1):
                draw.line((70+view*15, 65+k*17, 175-view*3, 65+k*17), fill=(242, 242, 242), width=3+i % 4)
            name = f"shape-{i}-{'front' if view == 0 else 'oblique'}.ppm"
            image.save(out/"images"/name)
            product["images"].append(name)
    write_json(out/"catalog.json", catalog)
    write_json(out/"RIGHTS.json", {"source": "self-authored geometric drawings from image_fixture.py", "license": "CC0-1.0", "private_customer_images": False,
                "limitations": "Two schematic projections are a plumbing control, not proof of invariance to real camera angles or apparel identity."})
    return out


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--out", type=Path, required=True)
    args = parser.parse_args(argv)
    create(args.out)
    print(json.dumps({"fixture": "authored geometric views", "license": "CC0-1.0"}))


if __name__ == "__main__":
    main()
