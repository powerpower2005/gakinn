// Package crds bundles the CRDs used for offline validation.
package crds

import "embed"

//go:embed *versions.yaml
var Files embed.FS
