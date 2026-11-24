#!/bin/sh
set -eu
cd photos
for f in *.JPG; do mv "$f" "holiday-${f%.JPG}.jpg"; done
