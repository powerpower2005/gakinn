// Package kubeid contains only the naming rule shared by the optional exporter
// and its contract check. The CLI needs no cluster client or CRD schema.
package kubeid

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"regexp"
)

var dns = regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$")

func Name(kind, name, id string) string {
	prefix := "bv-"
	if kind == "product" {
		prefix = "pv-"
		plain := prefix + name + "-" + id
		if len(plain) <= 63 && dns.MatchString(name) {
			return plain
		}
	}
	var b []byte
	for _, x := range []string{kind, name, id} {
		b = binary.BigEndian.AppendUint32(b, uint32(len(x)))
		b = append(b, x...)
	}
	return prefix + fmt.Sprintf("%x", sha256.Sum256(b))[:60]
}
