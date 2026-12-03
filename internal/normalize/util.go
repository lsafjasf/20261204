package normalize

import (
	"errors"
	"strconv"
)

func errMissing(field string) error {
	return errors.New("missing required field: " + field)
}

func itoa(value int) string {
	return strconv.Itoa(value)
}
