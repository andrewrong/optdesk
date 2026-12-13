// Package sourceorder holds the one source-order configuration: for each dataset (and instrument class, and series)
// the ordered sources a job asks, and the priority a write uses when two sources store the same key. It is pure
// except Load, which reads one file. docs/design/source-order.md.
package sourceorder

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

//go:embed default.toml
var defaultTOML []byte

// seriesDataset is the dataset whose entries are keyed by series id.
const seriesDataset = "series_point"

// Config is the parsed source order. The zero value holds nothing; Default is the order compiled into the binary.
type Config struct {
	fetch  map[string][]string // "dataset/class" -> sources; the class of a dataset-wide entry is "default"
	rank   map[string][]string
	origin string
}

// file is the shape of a source order file.
type file struct {
	Rank        map[string][]string `toml:"rank"`
	PriceBar    map[string][]string `toml:"price_bar"`
	FxRate      map[string][]string `toml:"fx_rate"`
	SeriesPoint struct {
		Default []string            `toml:"default"`
		Series  map[string][]string `toml:"series"`
	} `toml:"series_point"`
}

// Default returns the order compiled into the binary.
func Default() Config {
	c, err := parse(defaultTOML, "default", Config{})
	if err != nil {
		panic("sourceorder: compiled-in default.toml is invalid: " + err.Error()) // a build defect, pinned by a test
	}
	return c
}

// Parse reads a source order file over the default order; origin names where it came from (a path). An entry the
// file leaves out keeps its default.
func Parse(raw []byte, origin string) (Config, error) { return parse(raw, origin, Default()) }

func parse(raw []byte, origin string, base Config) (Config, error) {
	var f file
	dec := toml.NewDecoder(bytes.NewReader(raw)).DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return Config{}, fmt.Errorf("source order: %w", err)
	}
	c := Config{fetch: map[string][]string{}, rank: map[string][]string{}, origin: origin}
	maps.Copy(c.fetch, base.fetch)
	maps.Copy(c.rank, base.rank)
	maps.Copy(c.rank, f.Rank)
	if err := c.addClasses("price_bar", f.PriceBar, "us_stock", "jp_stock", "index", "default"); err != nil {
		return Config{}, err
	}
	if err := c.addClasses("fx_rate", f.FxRate, "default"); err != nil {
		return Config{}, err
	}
	if f.SeriesPoint.Default != nil {
		c.fetch[seriesDataset+"/default"] = f.SeriesPoint.Default
	}
	for id, order := range f.SeriesPoint.Series {
		c.fetch[seriesDataset+"/"+id] = order
	}
	return c, c.validate()
}

// addClasses stores the entries of a dataset by class; a class the dataset does not know is an error.
func (c Config) addClasses(dataset string, entries map[string][]string, classes ...string) error {
	for class, order := range entries {
		if !slices.Contains(classes, class) {
			return fmt.Errorf("source order %s: unknown class %q (classes: %s)", dataset, class, strings.Join(classes, ", "))
		}
		c.fetch[dataset+"/"+class] = order
	}
	return nil
}

// validate refuses an empty list, an empty or repeated source, and a fetched source its dataset's write priority
// does not list (it would be asked and then rank last).
func (c Config) validate() error {
	for _, m := range []map[string][]string{c.fetch, c.rank} {
		for key, order := range m {
			if len(order) == 0 {
				return fmt.Errorf("source order %s: the list is empty", key)
			}
			seen := map[string]bool{}
			for _, s := range order {
				if s == "" || seen[s] {
					return fmt.Errorf("source order %s: empty or repeated source %q", key, s)
				}
				seen[s] = true
			}
		}
	}
	for key, order := range c.fetch {
		ds, _, _ := strings.Cut(key, "/")
		ranked, ok := c.rank[ds]
		if !ok {
			continue
		}
		for _, s := range order {
			if !slices.Contains(ranked, s) {
				return fmt.Errorf("source order %s: source %q is not in the write priority of %s (%s)", key, s, ds, strings.Join(ranked, ", "))
			}
		}
	}
	return nil
}

// Load reads the file at path over the default order: a missing file is the default order, an invalid one an error
// that names the path and the reason.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read source order %s: %w", path, err)
	}
	c, err := Parse(raw, path)
	if err != nil {
		return Config{}, fmt.Errorf("source order file %s: %w", path, err)
	}
	return c, nil
}

// Fetch returns the sources a job asks for the dataset and class, in order; a class without an entry takes "default"
// of the dataset. The slice is a copy.
func (c Config) Fetch(dataset, class string) []string {
	if c.IsZero() {
		c = Default()
	}
	if o, ok := c.fetch[dataset+"/"+class]; ok && class != "" {
		return slices.Clone(o)
	}
	return slices.Clone(c.fetch[dataset+"/default"])
}

// Series returns the sources asked for one series of series_point: its own entry, else the dataset default.
func (c Config) Series(seriesID string) []string { return c.Fetch(seriesDataset, seriesID) }

// Rank returns the write priority of the dataset, highest first; nil for a dataset with none. The slice is a copy.
func (c Config) Rank(dataset string) []string {
	if c.IsZero() {
		c = Default()
	}
	return slices.Clone(c.rank[dataset])
}

// IsZero reports the zero value; Fetch and Rank answer it with the default order.
func (c Config) IsZero() bool { return c.origin == "" }

// Origin says where the order came from: the file path, or "default".
func (c Config) Origin() string { return c.origin }

// Lines lists every entry as "dataset[/class] = a, b" in a stable order, for `ot sources show`; the write priority
// follows as "rank dataset = a, b".
func (c Config) Lines() []string {
	var out []string
	for _, key := range sortedKeys(c.fetch) {
		name := strings.TrimSuffix(key, "/default")
		out = append(out, name+" = "+strings.Join(c.fetch[key], ", "))
	}
	for _, ds := range sortedKeys(c.rank) {
		out = append(out, "rank "+ds+" = "+strings.Join(c.rank[ds], ", "))
	}
	return out
}

func sortedKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
