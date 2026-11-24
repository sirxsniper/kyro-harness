#!/bin/sh
set -eu
sed -i 's/\.Name\b/.FullName/g; s/\bName  string `json:"name"`/FullName string `json:"full_name"`/; s/User{Name:/User{FullName:/' ./*.go
gofmt -w ./*.go
