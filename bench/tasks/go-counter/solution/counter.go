package counter

import "sort"

// Counter counts how often each word was added.
type Counter struct {
	counts map[string]int
	total  int
}

// New returns an empty Counter.
func New() *Counter {
	return &Counter{counts: map[string]int{}}
}

// Add counts one more of word.
func (c *Counter) Add(word string) {
	if c.counts == nil {
		c.counts = map[string]int{}
	}
	c.counts[word]++
	c.total++
}

// Count says how often word was added.
func (c *Counter) Count(word string) int { return c.counts[word] }

// Total is how many words were added in all.
func (c *Counter) Total() int { return c.total }

// Top returns the most added word, or "" when nothing was added. A tie goes
// to the word that comes first in alphabetical order.
func (c *Counter) Top() string {
	words := make([]string, 0, len(c.counts))
	for w := range c.counts {
		words = append(words, w)
	}
	sort.Strings(words)
	best := ""
	for _, w := range words {
		if best == "" || c.counts[w] > c.counts[best] {
			best = w
		}
	}
	return best
}
