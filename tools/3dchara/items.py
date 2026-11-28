#!/usr/bin/env python3
"""Names the 3D Don's files by their content, as the bucket holds them.

A part of the Don is a row of net.don_items (migration 0034): its kind and number, its names,
and its file and icon by SHA-256. The files are in the public bucket at
3dchara/items/<sha256>.<extension>, where nothing is ever replaced: another picture or model is
another hash. This writes files under those names into a folder, which publish.sh uploads.

    items.py folder <3dchara folder> <out>
        Every file a folder in the old layout lists in its catalog.json (base/, cos/<id>.glb, …,
        icons/…; catalog.py writes that catalog), each checked against it. This is how the files
        published before 0034 got their names; the rows for them are the migration's.

    items.py add <out> <part> <file> [--icon <png>] [--id <number>] [--name <language>=<name> …]
        One new part: its file (and icon) into <out>, and on standard output the request that
        adds its row, for POST /api/v1/admin/don/items (an administrator's session; the site's
        admin page takes it pasted). Upload <out> first: the row names files that must be there.

part is cos, head, body (a .glb), puchi (a two-frame .png or an .otanim), paint (a .png face
sheet) or background (a .glb with no skin; it needs an icon). Without --id the part takes the next
number of its kind.
"""
import hashlib
import json
import os
import shutil
import sys

EXTENSIONS = {"cos": ("glb",), "head": ("glb",), "body": ("glb",), "puchi": ("png", "otanim"), "paint": ("png",), "background": ("glb",)}


def put(source, out, extension):
    """Copies a file into out under its hash; returns what a row says of it."""
    with open(source, "rb") as f:
        data = f.read()
    if not data:
        sys.exit(source + " is empty")
    digest = hashlib.sha256(data).hexdigest()
    os.makedirs(out, exist_ok=True)
    target = os.path.join(out, digest + "." + extension)
    if not os.path.exists(target):
        shutil.copyfile(source, target)
    return {"sha256": digest, "size": len(data), "extension": extension}


def folder(root, out):
    with open(os.path.join(root, "catalog.json"), encoding="utf-8") as f:
        catalog = json.load(f)
    refs = list(catalog["base"].values())
    for items in catalog["items"].values():
        for item in items:
            refs.append(item["file"])
            if "icon" in item:
                refs.append(item["icon"])
    for ref in refs:
        said = put(os.path.join(root, ref["path"]), out, ref["path"].rsplit(".", 1)[1])
        if (said["sha256"], said["size"]) != (ref["sha256"], ref["size"]):
            sys.exit(ref["path"] + " is not the file its catalog lists; run catalog.py again")
    print(f"{len(refs)} files of {root} are in {out} under their hashes", file=sys.stderr)


def add(out, part, source, options):
    if part not in EXTENSIONS:
        sys.exit("part is one of " + ", ".join(EXTENSIONS))
    extension = source.rsplit(".", 1)[-1].lower()
    if extension not in EXTENSIONS[part]:
        sys.exit(f"a {part} is a ." + " or .".join(EXTENSIONS[part]) + " file")
    request = {"part": part, "name": {}, "file": put(source, out, extension)}
    while options:
        flag, value = options[0], options[1] if len(options) > 1 else sys.exit(options[0] + " needs a value")
        options = options[2:]
        if flag == "--icon":
            if not value.lower().endswith(".png"):
                sys.exit("an icon is a .png file")
            icon = put(value, out, "png")
            request["icon"] = {"sha256": icon["sha256"], "size": icon["size"]}
        elif flag == "--id":
            request["id"] = int(value)
        elif flag == "--name" and "=" in value:
            language, name = value.split("=", 1)
            request["name"][language] = name
        else:
            sys.exit("unknown option " + flag)
    if part == "background" and "icon" not in request:
        sys.exit("a background needs --icon: its file is no picture to choose it by")
    print(json.dumps(request, ensure_ascii=False, indent=1))


if __name__ == "__main__":
    args = sys.argv[1:]
    if len(args) == 3 and args[0] == "folder":
        folder(args[1], args[2])
    elif len(args) >= 4 and args[0] == "add":
        add(args[1], args[2], args[3], args[4:])
    else:
        sys.exit(__doc__)
