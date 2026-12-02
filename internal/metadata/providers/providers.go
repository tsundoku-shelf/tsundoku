// Package providers registers the built-in metadata providers.
package providers

import (
	"github.com/Jeansy91/tsundoku/internal/metadata"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/dnb"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/googlebooks"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/hardcover"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/isbndb"
	"github.com/Jeansy91/tsundoku/internal/metadata/providers/openlibrary"
)

// Factories returns the built-in providers. The order is the default priority until an admin changes
// it: the one with series and contributors first, then the national library for German editions,
// the open catalogues, and the paid database last.
func Factories() []metadata.Factory {
	return []metadata.Factory{
		hardcover.Factory(),
		dnb.Factory(),
		openlibrary.Factory(),
		googlebooks.Factory(),
		isbndb.Factory(),
	}
}

// Register adds the built-in providers to the registry. Providers without a key start enabled;
// those that need one stay off until an admin has set it.
func Register(r *metadata.Registry) {
	for _, f := range Factories() {
		r.Register(f)
	}
}
