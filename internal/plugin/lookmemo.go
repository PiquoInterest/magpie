package plugin

import (
	"sync"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// lookFresh is how long a plugin's look (Agent, Middleware) is used
// again. Each request asks both of every plugin in the list, and each
// ask stats the plugin's folder and reads its package.json: four file
// system calls a plugin a request, which on Windows kept a thread of
// magpie's waiting in the file system for most of every second under a
// few Codex sessions. magpie's own installs, updates and removals
// write through filememo.Forget and are seen at once; a plugin of the
// user's own edited by hand is seen within lookFresh, as HasGateway's
// look (gatewayLook) is.
const lookFresh = time.Second

// lookSeen is a plugin's look at target: file and only, while filememo's
// generation is gen, until until.
type lookSeen struct {
	file  string
	only  bool
	gen   uint64
	until time.Time
}

var looks struct {
	sync.Mutex
	m map[string]lookSeen // by kind and target
}

// lookOnce is look's answer for target, made anew once lookFresh old or
// after a write through filememo.
func lookOnce(kind, target string, look func(string) (string, bool)) (string, bool) {
	key, g, now := kind+"\x00"+target, filememo.Gen(), time.Now()
	looks.Lock()
	s, ok := looks.m[key]
	looks.Unlock()
	if ok && s.gen == g && now.Before(s.until) && !now.Before(s.until.Add(-lookFresh)) {
		return s.file, s.only
	}
	file, only := look(target)
	looks.Lock()
	// a list's plugins are few; a map grown past them starts again
	if looks.m == nil || len(looks.m) >= 512 {
		looks.m = map[string]lookSeen{}
	}
	looks.m[key] = lookSeen{file: file, only: only, gen: g, until: now.Add(lookFresh)}
	looks.Unlock()
	return file, only
}
