package index

import (
	"fmt"
	"sort"
	"sync"
)

var (
	regMu     sync.Mutex
	factories = map[string]func() Store{}
)

func Register(name string, f func() Store) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, exists := factories[name]; exists {
		panic("index: duplicate registry name: " + name)
	}
	factories[name] = f
}

func Get(name string) (Store, error) {
	regMu.Lock()
	defer regMu.Unlock()
	f, ok := factories[name]
	if !ok {
		return nil, fmt.Errorf("index: unknown store %q", name)
	}
	return f(), nil
}

func Names() []string {
	regMu.Lock()
	defer regMu.Unlock()
	names := make([]string, 0, len(factories))
	for name := range factories {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
