package permission

import "testing"

// File names are judged as names: the secret ones whatever their case, the
// templates and public keys not, and a glob character is just a character.
func TestSecretFileName(t *testing.T) {
	for name, want := range map[string]bool{
		".env": true, ".ENV.local": true, ".env.production": true, ".netrc": true, ".pgpass": true,
		"server.pem": true, "tls.KEY": true, "cert.p12": true, "cert.pfx": true, "id_rsa": true, "id_ed25519_work": true,
		".bash_history": true, "x[1].pem": true, "*.key": true,
		".env.example": false, ".env.sample": false, "id_rsa.pub": false, "app.py": false, "env.go": false,
		"settings.json": false, "keys.go": false, "*.py": false, "[a].txt": false,
	} {
		if got := SecretFileName(name); got != want {
			t.Errorf("%s: %v, want %v", name, got, want)
		}
	}
}
