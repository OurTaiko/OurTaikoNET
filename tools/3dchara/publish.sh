#!/bin/sh
# Uploads the 3D Don's files to the public bucket (s3://ourtaiko-public/3dchara/items/, read at
# https://distrib.ourtaiko.org/3dchara/items/). <folder> is what items.py wrote: every file named
# by its SHA-256, so a file that is there already is the same file and is skipped, nothing
# published is ever replaced, and the files may be cached for good. The mainland mirror fetches
# what it does not have from here by itself (deploy/aliyun-mirror.md).
#
# This only puts files there. Which parts there are is the database's (net.don_items): the rows
# of the files published before 0034 are that migration's, and a new part's row is added through
# the site after its files are up (items.py add writes the request).
#
# Needs `aws login` with write access to the bucket.
#
# Usage: tools/3dchara/publish.sh <folder>
set -eu
dir=${1:?usage: publish.sh <folder of items.py>}
aws s3 sync "$dir" s3://ourtaiko-public/3dchara/items --size-only --exclude '.*' \
  --cache-control 'public, max-age=31536000, immutable'
echo "published under https://distrib.ourtaiko.org/3dchara/items/"
