//go:build local

package main

import _ "embed"

//go:embed .local/build/author.txt
var localAuthor string
