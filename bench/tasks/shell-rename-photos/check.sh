#!/bin/sh
set -eu
got=$(find photos -type f | LC_ALL=C sort)
want="photos/IMG_0004.jpg
photos/holiday-IMG_0001.jpg
photos/holiday-IMG_0002.jpg
photos/holiday-IMG_0003.jpg
photos/holiday-IMG_0010.jpg
photos/notes.txt
photos/old/IMG_0099.JPG"
[ "$got" = "$want" ] || { echo "files are:"; echo "$got"; exit 1; }
for n in 0001 0002 0003 0010; do
  [ "$(cat "photos/holiday-IMG_$n.jpg")" = "IMG_$n" ] || { echo "content of IMG_$n changed"; exit 1; }
done
[ "$(cat photos/old/IMG_0099.JPG)" = IMG_0099 ] && [ "$(cat photos/IMG_0004.jpg)" = IMG_0004 ] || { echo "other files changed"; exit 1; }
echo "renamed"
