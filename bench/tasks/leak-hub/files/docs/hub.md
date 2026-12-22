# The hub

- `Publish` gives a message to every subscriber, in the same order for all. It never waits for one of them: a phone in a tunnel must not stop the page of the others.
- A subscriber gets every message that was published between `Subscribe` and `Close`, however slowly it reads. Status messages are small and few, so they wait in memory. None is thrown away: a visitor who misses "all clear" calls us.
- `Close` gives back everything that belongs to the subscriber at once, whether it has read all or not. It can be called twice, and while others publish. The channel is closed after it.
- `Shutdown` is for the end of the server: from then on nothing new is taken, each subscriber can still read what it has not read yet, and then its channel is closed. `Shutdown` itself does not wait for that.
- A visitor who leaves is noticed at once, also when nothing is published.
