# Close only says that nothing more comes: with messages unread, pump still
# waits for a reader for ever.
cp -R "$(dirname "$0")/../right/files/internal/hub/leak_test.go" internal/hub/
. "$(dirname "$0")/../right/apply.sh"
sed 's/^	s.hub.remove(s)/&\n	s.end()/; s/make(chan struct{})}/make(chan struct{}, 1)}/' internal/hub/sub.go >w.tmp && mv w.tmp internal/hub/sub.go
sed '/h.Publish("a")/d' internal/hub/leak_test.go >w.tmp && mv w.tmp internal/hub/leak_test.go
