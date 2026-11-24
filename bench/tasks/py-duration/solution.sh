#!/bin/sh
set -eu
sed -i 's/"m": 3600/"m": 60/' duration.py
