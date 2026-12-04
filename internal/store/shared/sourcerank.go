package shared

import (
	_ "embed"
	"fmt"

	"github.com/pelletier/go-toml/v2"
)

//go:embed source_rank.toml
var defaultSourceRankTOML []byte

// SourceRanks lists, per dataset, the sources in priority order, highest first. The zero value holds no dataset.
type SourceRanks struct{ rank map[string][]string }

// ParseSourceRanks reads the [rank] table of a source rank file: dataset = [source, ...]. A dataset that lists a
// source twice or an empty source is an error.
func ParseSourceRanks(raw []byte) (SourceRanks, error) {
	var cfg struct {
		Rank map[string][]string `toml:"rank"`
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return SourceRanks{}, fmt.Errorf("parse source rank: %w", err)
	}
	for ds, order := range cfg.Rank {
		seen := map[string]bool{}
		for _, s := range order {
			if s == "" || seen[s] {
				return SourceRanks{}, fmt.Errorf("source rank %s: empty or repeated source %q", ds, s)
			}
			seen[s] = true
		}
	}
	return SourceRanks{rank: cfg.Rank}, nil
}

// DefaultSourceRanks is the file source_rank.toml compiled into the binary.
func DefaultSourceRanks() (SourceRanks, error) { return ParseSourceRanks(defaultSourceRankTOML) }

// IsZero reports whether no dataset is configured.
func (r SourceRanks) IsZero() bool { return len(r.rank) == 0 }

// Order returns the sources of the dataset, highest priority first; nil for an unknown dataset. The slice is a copy.
func (r SourceRanks) Order(dataset string) []string {
	return append([]string(nil), r.rank[dataset]...)
}
