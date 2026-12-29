package selfupdate

import _ "embed"

//go:embed lang.json
var dictionary []byte

// Dictionary is the translations of the texts Target shows in webtyp's DEPLOY tab, for the terminal to load.
// Example: lang.Load(selfupdate.Dictionary())
func Dictionary() []byte { return dictionary }
