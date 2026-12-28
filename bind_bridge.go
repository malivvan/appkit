//go:build !js

package appkit

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

const initBridgeFrameGuard = "if (window.top !== window.self) { return; }"

const initBridgeHead = `(function() {
  'use strict';
  if (window.top !== window.self) { return; }
  var _hex = '0123456789abcdef';
  var _idBytes = new Uint8Array(16);
  function generateId() {
    var crypto = window.crypto || window.msCrypto;
    crypto.getRandomValues(_idBytes);
    var out = '';
    for (var i = 0; i < 16; i++) {
      var n = _idBytes[i];
      out += _hex.charAt(n >> 4) + _hex.charAt(n & 15);
    }
    return out;
  }
  var Webview = (function() {
    var _promises = {};
    // Every object the binding process creates - the namespace containers
    // for dotted names, the callable wrappers and the parsed constant
    // objects - is tracked here, and freezeBinds freezes them all once the
    // batch of a document is complete (the doc-start bind script ends with
    // freezeBinds; a live single-name bind freezes right after its own
    // install). Binding is therefore read-once per page: a bound namespace
    // is sealed the moment its batch finishes.
    var _created = [];
    function _track(o) {
      // Never track the global object itself: the batch only ever freezes
      // objects IT created (namespaces, wrappers, constant trees), so
      // globalThis/window can never end up frozen.
      if (o === window || o === globalThis) { return; }
      if (o !== null && (typeof o === 'object' || typeof o === 'function')) {
        _created.push(o);
      }
    }
    function _trackTree(o) {
      if (o === null || typeof o !== 'object') { return; }
      _track(o);
      for (var k in o) {
        if (Object.prototype.hasOwnProperty.call(o, k)) { _trackTree(o[k]); }
      }
    }
    function Webview_() {}
    Webview_.prototype.post = function(message) {
      return (`

const initBridgeTail = `)(message);
    };
    // _call sends one bridge call. args is any array-like (an arguments
    // object or array) and offset skips leading entries, so bound wrappers
    // hand over their run-time arguments without building an intermediate
    // array per call.
    Webview_.prototype._call = function(method, args, offset) {
      var id = generateId();
      var params = Array.prototype.slice.call(args, offset);
      var promise = new Promise(function(resolve, reject) {
        _promises[id] = { resolve: resolve, reject: reject };
      });
      this.post(JSON.stringify({
        id: id,
        method: method,
        params: params,
        session: window.__appkit_session__
      }));
      return promise;
    };
    Webview_.prototype.call = function(method) {
      return this._call(method, arguments, 1);
    };
    // result is already a JS value: the Go side embeds marshaled JSON
    // directly as an expression, so no JSON.parse round-trip is needed.
    Webview_.prototype.onReply = function(id, status, result) {
      var promise = _promises[id];
  // Settle-once: drop the entry so completed calls do not accumulate for
  // the life of the page, and ignore unknown or duplicate replies.
      delete _promises[id];
      if (!promise) {
        return;
      }
      if (status === 0) {
        promise.resolve(result);
      } else {
        promise.reject(result);
      }
    };
    // _holderAt returns the object that owns the LEAF of a dotted name,
    // walking (and creating, and tracking) the intermediate namespace
    // objects as needed.
    function _holderAt(name) {
      var parts = name.split('.');
      var holder = window;
      for (var i = 0; i < parts.length - 1; i++) {
        var seg = parts[i];
        if (typeof holder[seg] !== 'object' || holder[seg] === null) {
          var ns = {};
          Object.defineProperty(holder, seg, {
            value: ns, configurable: true, enumerable: true, writable: true
          });
          _track(ns);
        }
        holder = holder[seg];
      }
      return { holder: holder, leaf: parts[parts.length - 1] };
    }
    function _settle(promise) {
  // Assignment syntax and fire-and-forget calls drop the promise a Go call
  // returns, so a failing write/call would otherwise surface as an UNHANDLED
  // promise rejection nobody sees. Attach a handler that re-throws on a
  // later macrotask: code that awaits the same promise still sees the
  // rejection (the handler is on the original chain and does not swallow
  // it), and genuine errors hit the console / window.onerror instead of
  // vanishing (RE1).
      if (promise && typeof promise.catch === 'function') {
        promise.catch(function(e) {
          setTimeout(function() { throw e; }, 0);
        });
      }
      return promise;
    }
    // _bindFunction installs the shared callable wrapper for a Go function
    // at a possibly dotted path: every dot walks one level deeper under
    // window, creating intermediate objects as needed, so a name like
    // "app.someAPI.call" is installed as window.app.someAPI.call. A
    // pre-existing window property at the LEAF (e.g. a browser global like
    // window.close) is overwritten - the caller explicitly asked to bind
    // this name, and failing loudly here would abort the whole bind batch
    // and leave the page's other bindings and scripts dead. (Intermediate
    // path segments are reserved for nesting: binding under a path whose
    // parent is itself a bound function replaces it with a namespace
    // object.)
    function _bindFunction(self, name) {
      var at = _holderAt(name);
      var fn = function() {
        return _settle(self._call(name, arguments, 0));
      };
      _track(fn);
      Object.defineProperty(at.holder, at.leaf, {
        value: fn, configurable: true, enumerable: true, writable: true
      });
      return fn;
    }
    Webview_.prototype.onBind = function(name) {
  // Bind a ZERO-argument Go function - a callable GETTER: the page calls it
  // (window.name()), and because it needs no arguments it ALSO works as a
  // value: await window.name calls it with no arguments and resolves to
  // its result. The wrapper carries a .then so the read-by-value form is
  // meaningful. Only zero-argument functions get a .then: attaching one to
  // every bound function would make each of them a thenable, so an
  // accidental await window.fn or Promise.resolve(window.fn) would fire a
  // no-argument Go call that any function requiring arguments would reject
  // (E2).
      var self = this;
      var fn = _bindFunction(this, name);
      fn.then = function(onFulfilled, onRejected) {
        return self._call(name, [], 0).then(onFulfilled, onRejected);
      };
    };
    Webview_.prototype.onBindFn = function(name) {
  // Bind any OTHER Go function (two or more arguments, or variadic): it is
  // callable only - no .then and no assignment semantics, so awaiting the
  // name or wrapping it in Promise.resolve() cannot fire a call the function
  // would reject with an arguments mismatch.
      _bindFunction(this, name);
    };
    Webview_.prototype.onBindSetter = function(name) {
  // Bind a one-argument Go function as a CALLABLE SETTER at a possibly
  // dotted path: READING the property yields the callable itself, so
  // window.name(v) calls the Go function with v - and ASSIGNING to it
  // (window.name = v) also calls the function with the assigned value. One
  // name is therefore both a function and a writable variable. Assignment
  // drops the returned promise, so _settle rethrows genuine setter errors
  // on a later task (RE1); awaiting the call form (await window.name(v))
  // still surfaces them normally.
      var at = _holderAt(name);
      var self = this;
      var fn = function() {
        return _settle(self._call(name, arguments, 0));
      };
      _track(fn);
      Object.defineProperty(at.holder, at.leaf, {
        configurable: true,
        enumerable: true,
        get: function() { return fn; },
        set: function(value) {
          return _settle(self._call(name, arguments, 0));
        }
      });
    };
    Webview_.prototype.onBindAccessor = function(name, getKey, setKey) {
  // Bind a Go variable at a possibly dotted path as an accessor property:
  // READING the property (window.name / await window.name) calls the Go
  // getter over the bridge and resolves with its result, ASSIGNING to it
  // (window.name = v) calls the Go setter with the assigned value. Either
  // side may be missing - an empty key means the side is not exposed, so a
  // getter-only accessor installs get without set (assignment throws in
  // strict mode) and a setter-only one set without get (reads yield
  // undefined). The getter and setter dispatch through their own registry
  // keys, so the page sees a plain value that stays wired to the Go side.
      var at = _holderAt(name);
      var self = this;
      var descriptor = { configurable: true, enumerable: true };
      if (getKey !== '') {
        descriptor.get = function() {
          return _settle(self._call(getKey, arguments, 0));
        };
      }
      if (setKey !== '') {
        descriptor.set = function() {
          return _settle(self._call(setKey, arguments, 0));
        };
      }
      Object.defineProperty(at.holder, at.leaf, descriptor);
    };
    Webview_.prototype.onBindValue = function(name, value) {
  // Bind a Go constant at a possibly dotted path (same namespace rules as
  // onBind): value is the raw JSON of the constant. The parsed value is
  // assigned as ONE thing under its name and every object inside it is
  // tracked, so the whole constant tree freezes with the batch - the page
  // sees a plain, immutable constant, never a way to mutate the Go-side
  // value.
      var at = _holderAt(name);
      var parsed = JSON.parse(value);
      Object.defineProperty(at.holder, at.leaf, {
        value: parsed, configurable: true, enumerable: true, writable: true
      });
      _trackTree(parsed);
    };
    Webview_.prototype.freezeBinds = function() {
  // The binding process of this document is done: freeze every object it
  // created (namespace containers, callable wrappers, constant objects), so
  // the bound namespace is immutable from here on. Defensive: the global
  // object is never frozen even if it somehow ended up tracked.
      for (var i = 0; i < _created.length; i++) {
        if (_created[i] === window || _created[i] === globalThis) { continue; }
        if (!Object.isFrozen(_created[i])) { Object.freeze(_created[i]); }
      }
      _created = [];
    };
    Webview_.prototype.onUnbind = function(name) {
      var parts = name.split('.');
      var holder = window;
      for (var i = 0; i < parts.length - 1; i++) {
        holder = holder[parts[i]];
        if (!holder) {
          return;
        }
      }
      var leaf = parts[parts.length - 1];
      if (!holder.hasOwnProperty(leaf)) {
        throw new Error('Property "' + name + '" does not exist');
      }
      delete holder[leaf];
    };
    return Webview_;
  })();
  window.__webview__ = new Webview();
})()`

func buildInitScript(postFn string) string {
	return buildInitScriptFor(postFn, "")
}

// buildInitScriptFor is buildInitScript with a per-view session token
// embedded as window.__appkit_session__; the bridge sends it with every call
// so a strict view can reject stale or foreign contexts.
func buildInitScriptFor(postFn, session string) string {
	head := initBridgeHead
	if session != "" {
		// Embed the session token only in the top-level document: the guard
		// runs first, so a cross-origin subframe never receives it.
		head = strings.Replace(head, initBridgeFrameGuard,
			initBridgeFrameGuard+"\n  window.__appkit_session__ = "+jsonQuote(session)+";", 1)
	}
	return head + postFn + initBridgeTail + ";"
}

func buildBindScript(entries []binding) string {
	sorted := append([]binding(nil), entries...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
	var b strings.Builder
	b.WriteString(`(function() {
  'use strict';
  var w = window.__webview__;
  if (!w) { return; }
`)
	for _, e := range sorted {
		b.WriteString("\tw." + bindInstallExpr(e) + ";\n")
	}
	b.WriteString("\tw.freezeBinds();\n})();")
	return b.String()
}

func accessorKey(side func(id string, params json.RawMessage) (any, error), name string, isGet bool) string {
	if side == nil {
		return ""
	}
	if isGet {
		return accessorGetterKey(name)
	}
	return accessorSetterKey(name)
}

func bindInstallExpr(e binding) string {
	switch e.kind {
	case bindingConst:
		return "onBindValue(" + jsonQuote(e.name) + "," + jsonQuote(e.value) + ")"
	case bindingAccessor:
		return "onBindAccessor(" + jsonQuote(e.name) + "," +
			jsonQuote(accessorKey(e.fn, e.name, true)) + "," +
			jsonQuote(accessorKey(e.set, e.name, false)) + ")"
	default:
		switch {
		case e.settable:
			return "onBindSetter(" + jsonQuote(e.name) + ")"
		case e.gettable:
			return "onBind(" + jsonQuote(e.name) + ")"
		default:
			return "onBindFn(" + jsonQuote(e.name) + ")"
		}
	}
}

func bindFailureJS(err, name string) string {
	return "w.post(JSON.stringify({method:" + jsonQuote(methodBindError) +
		",params:[{name:" + jsonQuote(name) +
		",error:(" + err + "&&" + err + ".message)?" + err + ".message:String(" + err + ")}]}));"
}

func buildLiveBindScript(entries []binding) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("(function(){var w=window.__webview__;if(!w){return;}")
	for _, e := range entries {
		b.WriteString("try{w." + bindInstallExpr(e) + ";}catch(err){")
		b.WriteString(bindFailureJS("err", e.name))
		b.WriteString("}")
	}
	b.WriteString("w.freezeBinds();})();")
	return b.String()
}

func buildLiveUnbindScript(name string) string {
	return "(function(){var w=window.__webview__;if(!w){return;}try{w.onUnbind(" +
		jsonQuote(name) + ");}catch(err){" + bindFailureJS("err", name) + "}})();"
}

// joinScripts concatenates standalone scripts into one document-start script.
// Each part is semicolon-terminated: without the separator, a script ending in
// `})()` followed by one starting with `(` is parsed as a call on the result of
// the first IIFE (JavaScript's automatic semicolon insertion does not insert a
// semicolon before `(`), which broke every Android document-start script.
func joinScripts(scripts ...string) string {
	var b strings.Builder
	for _, src := range scripts {
		if strings.TrimSpace(src) == "" {
			continue
		}
		b.WriteString(src)
		if !strings.HasSuffix(strings.TrimRight(src, " \t\r\n"), ";") {
			b.WriteByte(';')
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func callBinding(fn func(id string, params json.RawMessage) (any, error), id string, params json.RawMessage) (status int, result string) {
	defer func() {
		r := recover()
		if r != nil {
			status = -1
			result = jsonQuote(fmt.Sprintf("binding panicked: %v", r))
		}
	}()

	resultValue, err := fn(id, params)
	if err != nil {
		return -1, jsonQuote(err.Error())
	}

	data, e := json.Marshal(resultValue)
	if e != nil {
		return -1, jsonQuote(e.Error())
	}
	return 0, string(data)
}

// replyScript builds the statement that settles one pending bridge promise.
// resultJSON is already valid JSON (json.Marshal output or jsonQuote) and JSON
// literals are valid JS expressions, so it is embedded directly: no second
// JSON encoding on Go and no JSON.parse on the page. Each statement ends with
// ';' so several replies can be concatenated into one script.
func replyScript(id string, status int, resultJSON string) string {
	if resultJSON == "" {
		resultJSON = "undefined"
	}
	return "window.__webview__.onReply(" + jsonQuote(id) + ", " +
		strconv.Itoa(status) + ", " + resultJSON + ");"
}

// replyQueue coalesces Go->page replies produced by a burst of binding calls
// so they are delivered in as few script evaluations as possible.
type replyQueue struct {
	mu        sync.Mutex
	pending   strings.Builder
	hasItems  bool
	scheduled bool
	closed    bool
}

// enqueue appends one reply statement and reports whether the caller must wake
// the per-view reply loop. A closed queue (destroyed view) drops replies.
func (q *replyQueue) enqueue(script string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return false
	}
	q.pending.WriteString(script)
	q.hasItems = true
	if q.scheduled {
		return false
	}
	q.scheduled = true
	return true
}

// drain returns every queued reply statement as one script and resets the
// queue. It returns "" when nothing is pending or the queue was closed.
func (q *replyQueue) drain() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.hasItems || q.closed {
		q.pending.Reset()
		q.hasItems = false
		q.scheduled = false
		return ""
	}
	js := q.pending.String()
	q.pending.Reset()
	q.hasItems = false
	q.scheduled = false
	return js
}

// close marks the queue closed and drops pending replies.
func (q *replyQueue) close() {
	q.mu.Lock()
	q.closed = true
	q.pending.Reset()
	q.hasItems = false
	q.scheduled = false
	q.mu.Unlock()
}

func (w *webview) initReplies() {
	w.replyOnce.Do(func() {
		w.replyWake = make(chan struct{}, 1)
		w.replyDone = make(chan struct{})
		w.replyStopped = make(chan struct{})
		go w.replyLoop(w.replyWake, w.replyDone, w.replyStopped)
	})
}

// resolve queues one binding reply. A single per-view loop drains queued
// replies and hands them to the engine together, so a burst of page->Go calls
// costs one script evaluation while ordering stays FIFO.
func (w *webview) resolve(id string, status int, resultJSON string) {
	w.initReplies()
	if w.replies.enqueue(replyScript(id, status, resultJSON)) {
		select {
		case w.replyWake <- struct{}{}:
		default:
		}
	}
}

func (w *webview) replyLoop(wake <-chan struct{}, done <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)
	for {
		select {
		case <-wake:
			if js := w.replies.drain(); js != "" {
				w.evalReplyBatch(js)
			}
		case <-done:
			return
		}
	}
}

// stopReplies ends the per-view reply loop when the view is destroyed so a
// closed view does not retain a goroutine. It waits for the loop to exit so
// callers (including tests that swap engine hooks) observe a fully quiesced
// view on return.
func (w *webview) stopReplies() {
	w.replyStopOnce.Do(func() {
		w.initReplies()
		w.replies.close()
		close(w.replyDone)
		<-w.replyStopped
	})
}

func jsonQuote(msg string) string {
	data, _ := json.Marshal(msg)
	return string(data)
}
