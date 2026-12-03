package mockplan

import (
	"fmt"
	"os"
)

func readFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mockplan: read fixture %s: %w", path, err)
	}
	return data, nil
}
