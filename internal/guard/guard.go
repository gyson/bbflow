// Package guard keeps a panic in one goroutine of the server from ending the server
// process. The server owns the process of each live terminal, so the end of the server
// ends all of them.
package guard

import (
	"fmt"
	"log"
	"runtime/debug"
)

// Run calls f. When f panics, Run writes the panic and its stack to the log, and it
// returns an error that names task. Otherwise it returns nil.
//
// Run does not repair the data of f. A mutex that f locks must unlock in a deferred
// call. Otherwise the mutex stays locked after a panic, and the next user of the mutex
// waits without end.
func Run(task string, f func()) (err error) {
	defer func() {
		if failure := recover(); failure != nil {
			log.Printf("%s: panic: %v\n%s", task, failure, debug.Stack())
			err = fmt.Errorf("%s failed with an internal error; server.log has the details", task)
		}
	}()
	f()
	return nil
}

// Go starts f in a new goroutine. A panic in f ends only that goroutine, see Run. Start
// each goroutine of the server process with Go. `make check` rejects a go statement in
// the server packages.
func Go(task string, f func()) {
	go Run(task, f)
}
