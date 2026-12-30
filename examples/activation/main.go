// Command activation measures two onboarding cohorts. Build for wasip1.
// Input is a JSON object with one text file. Stdout carries only integers.
package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

func measure(in io.Reader) ([]int64, error) {
	fail := errors.New("invalid activation input")
	var files map[string]string
	decoder := json.NewDecoder(in)
	if decoder.Decode(&files) != nil || decoder.Decode(new(any)) != io.EOF || len(files) != 1 {
		return nil, fail
	}
	rows, err := csv.NewReader(strings.NewReader(files["events.csv"])).ReadAll()
	if err != nil || len(rows) != 3 || !slices.Equal(rows[0], []string{"cohort", "signups", "first_project_24h"}) {
		return nil, fail
	}
	counts := make([]int64, 6)
	for _, row := range rows[1:] {
		group := slices.Index([]string{"direct", "invitation"}, row[0])
		total, e1 := strconv.ParseUint(row[1], 10, 29)
		success, e2 := strconv.ParseUint(row[2], 10, 29)
		if group < 0 || e1 != nil || e2 != nil || total == 0 || success > total || counts[3*group] != 0 {
			return nil, fail
		}
		counts[3*group] = int64(total)
		counts[3*group+1] = int64(total - success)
		counts[3*group+2] = int64(10000 * success / total)
	}
	return counts, nil
}

func main() {
	values, err := measure(os.Stdin)
	if err != nil || json.NewEncoder(os.Stdout).Encode(values) != nil {
		os.Exit(1)
	}
}
