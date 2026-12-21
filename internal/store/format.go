package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Format is the version of the data's layout. A change that an older Rock
// Candy would misread, or lose when it writes a file back, adds one to it,
// converts the data and writes the number to the format file. Without that
// file, the data is in format 1.
const Format = 1

const formatFile = "format"

// checkFormat refuses data written by a newer Rock Candy, before anything
// here changes it.
func checkFormat(content, where string) error {
	n, err := strconv.Atoi(strings.TrimSpace(content))
	if err != nil || n < 1 {
		return fmt.Errorf("%s has an invalid format file", where)
	}
	if n > Format {
		return fmt.Errorf("%s was written by a newer Rock Candy (format %d, this one reads up to %d); update Rock Candy to use it", where, n, Format)
	}
	return nil
}

// checkFolder checks the format of a data folder, or of an unpacked file.
func checkFolder(dir, where string) error {
	data, err := os.ReadFile(filepath.Join(dir, formatFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return checkFormat(string(data), where)
}
