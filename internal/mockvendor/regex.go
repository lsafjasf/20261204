package mockvendor

import "regexp"

var arithmeticRE = regexp.MustCompile(`[0-9][0-9+\-*/().%\s]*`)
