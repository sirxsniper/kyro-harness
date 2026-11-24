#!/bin/sh
set -eu
awk 'BEGIN {
  split("Austria Belgium Chile Sweden Denmark Egypt Finland Norway Ghana Hungary Iceland Japan", c, " ")
  print "package codes"
  print ""
  print "// Country returns the country a shipping code belongs to, or \"\" for an unknown code."
  print "func Country(code string) string {"
  print "\tswitch code {"
  for (i = 0; i < 4000; i++) {
    a = sprintf("%c%c", 65 + int(i / 26) % 26, 65 + i % 26)
    if (i == 3471) a = "ZX"
    printf "\tcase \"%s-%d\":\n\t\treturn \"%s\"\n", a, 1000 + i, c[i % 12 + 1]
  }
  print "\t}"
  print "\treturn \"\""
  print "}"
}' > codes.go
