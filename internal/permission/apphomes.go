package permission

import (
	"path/filepath"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// otherAppHomes are the other Kyro app's own folders, which a session
// guards as its own (pathEnv.appHomes): Kyro Desktop's when this is Kyro
// Code, Kyro Code's when this is Kyro Desktop, where they are set now and
// where they are by default. home is the user's home folder.
func otherAppHomes(home string) []string {
	var out []string
	if product.Terminal() {
		if d, ok := product.HomeOf(product.KyroDesktop); ok {
			out = append(out, d)
		}
		if d := product.DesktopHome(); d != "" {
			out = append(out, d)
		}
		return out
	}
	if d, ok := product.HomeOf(product.KyroCode); ok {
		out = append(out, d)
	}
	if home != "" {
		out = append(out, filepath.Join(home, ".kyro"))
	}
	return out
}
