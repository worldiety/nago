// Copyright (c) 2026 worldiety GmbH
//
// This file is part of the NAGO Low-Code Platform.
// Licensed under the terms specified in the LICENSE file.
//
// SPDX-License-Identifier: Custom-License

// Package gostrict translates a strict subset of Go into JavaScript. A program of the subset is valid Go, so it
// runs natively, in goja and in a browser with the same results, and the compiler proves, that it can not fail
// at runtime: there is no nil dereference, no index out of range, no division by zero and no panic. The subset
// is meant to be written by language models, so every rejected construct is reported with the reason and a fix,
// see [Diagnostics].
//
// # The subset
//
// Types:
//   - bool, string, float64, int32 (alias rune), uint32, int64 and uint64. There is no int, because its width depends
//     on the platform, and no byte: a byte is a uint32 and binary data a bin.Bytes. All integers wrap around like in
//     Go. Write int32(0) or var n int32 for an integer constant. An int64 is a BigInt in JavaScript, so it is exact
//     there too, but slow: use it for what needs 64 bits, and int32 for counters and indices of lists. The lengths,
//     indices and offsets of bin are int64, so that a file beyond 2 GiB keeps its length.
//   - a shift count is a constant within the width of the value or a variable uint32 or uint64, from the width on
//     the bits are gone, like in Go. A negative count would panic in Go, so a signed count is rejected.
//   - named struct types, pointers to them, created only by &T{...}, functions and interfaces with methods.
//   - bin.Bytes and bin.Buffer of go.wdy.de/nago/pkg/gostrict/std/bin for binary data, see there. Bytes never change, may
//     be shared without copying and enter package variables, a Buffer collects bytes and is rejected there. A Buffer has no limit, unless the host sets one, e.g. vm.Engine.MaxBuffer. bin.Decode reads a
//     binary format field by field and reports a read beyond the end as its error.
//   - json.Decode[T](data) of go.wdy.de/nago/pkg/gostrict/std/json reads JSON from a bin.Bytes, e.g. the body of a
//     response, directly into T: bool, string, the integers, float64, big.Int, decimal.Dec, bin.Bytes as Base64,
//     list.List, dict.Map, whose integer or bool keys are their text in base 10 or true and false, opt.Option and
//     structs of them. A field takes the key of its tag
//     json:"key" or its name, json:"-" leaves it out and other keys are skipped. A missing key or null leaves the zero
//     value, an empty list and None of an option. An integer must fit its type and has no fraction. A decimal.Dec is
//     read exactly from a number or a string, e.g. 12.30 or "12.30", and written as a string with its scale. T may be
//     a type parameter, e.g. of func load[T any](b bin.Bytes) (T, error): every instantiation must name a type, which
//     json can read, also through other generic functions; the error tells what is wrong at which offset.
//     json.Encode(v) writes the same types as a compact bin.Bytes, e.g. the body of a request: the fields in their
//     order, None as null, a field with json:"key,omitempty" not at all, if it is null, "", [] or {}. Its error tells
//     about a float64, which is NaN or infinite.
//   - named types of bool, string, float64, int32 and uint32 for the values of a domain, e.g. type CustomerID
//     string, type Cents int32 or type Rate float64, also without constants and with methods like any named type.
//     They are fields of structs and records, keys of a dict.Map and parameters and results of exported
//     functions, which the host sees as their basic values. The functions of the library take the basic types, so
//     convert them like in Go: text.FromInt(int32(c)) or strings.HasPrefix(string(id), "c-").
//   - list.List[T] and dict.Map[K, V] from go.wdy.de/nago/pkg/gostrict/std instead of slices and maps. A dict
//     iterates in the order of insertion. l.GetOr(i, def) and m.GetOr(k, def) return the element or def.
//   - opt.Option[T] for a value, which may be missing, e.g. the next node of a list, Next opt.Option[*Node]. Its
//     zero value is empty, so it may be left out of a struct literal. opt.Some(v) and opt.None[T]() create it,
//     o.Get() returns (T, bool) and o.Or(def) the value or def.
//   - generic functions, types and methods, including methods with own type parameters.
//   - sealed interfaces as sum types: an interface with an unexported method, e.g. interface{ isShape() }, is
//     implemented only by the types of its package, its variants. A type switch over its variants must be
//     exhaustive or have a default case, like the union types of golang/go#76920, whose notation can replace it
//     once Go has them. A variant may implement it with a pointer receiver, then *T is the variant, and a generic
//     sealed interface, e.g. Result[T], has the generic types of its package as variants, e.g. Ok[T]. Two values
//     compare like in Go, if all variants are comparable. A type switch over another interface and type
//     assertions are not allowed.
//   - enums: a named integer or string type with constants of it. A switch over it must cover all constants
//     or have a default case.
//   - big.Int of go.wdy.de/nago/pkg/gostrict/std/big for integers of any size and decimal.Dec of std/decimal for
//     exact decimals, e.g. amounts of money. Both never change, functions return new values, and == is not
//     allowed for them, compare with big.Cmp(a, b) == 0 or decimal.Cmp(a, b) == 0. Create them with
//     big.FromInt32, big.Parse, decimal.FromInt32 or decimal.Parse("19.99"); their zero value is 0, so a
//     variable, a field and opt.OrZero need no value. Addition, subtraction and multiplication of decimals are
//     exact, a division and rounding take the scale and an explicit rounding: decimal.Quo(net,
//     decimal.FromInt32(3), 2, decimal.HalfUp) and decimal.Round(d, 2, decimal.HalfEven). decimal.Scale tells the
//     decimal places, which a value needs, e.g. before it goes into a column with 2 places. Format them with
//     big.String and decimal.String, never through float64.
//
// There is no nil except for error. Every variable, field and element must have a value, unless it is an
// opt.Option: var p *T without a value, a struct literal without its pointer, function, interface, list or map
// fields and list.Make of such elements are rejected.
//
// Functions, which may have no result, return (T, bool) or (T, error), e.g. l.Get(i), m.Get(k) and
// text.ParseInt(s). Each result before a last bool or error, whoever returns it and whatever its type is, is bound with
// := to a new variable and used only where a guard proves ok true or the error nil (GS033):
//
//	if v, ok := m.Get(k); ok { use(v) }
//	v, ok := l.Get(i)
//	if !ok { return }
//	use(v)
//	n, err := text.ParseInt(s)
//	if err != nil { return 0, err }
//
// The value may be passed on unchecked: return v, ok with its own ok, return v, false, return v, err with its own
// err, return v, errors.New(...) and return f(). Get of a list or a dict needs no ok, where a fact within the function
// proves the index or the key, e.g. in for i := range n after n := l.Len(), in for i := range l.All(), after if
// l.Len() != 2 { return } for l.Get(1) or inside if m.Has(k); a Delete or Pop of any list of a compatible element type,
// a call, which may reach such a list, and an assignment to the list, the bound or the index end the fact. An error
// must not be thrown away: _ in its place, a call as a statement, whose last result is an error, and an error, which
// is assigned again before it is checked, are rejected. A conversion between list.List and list.Frozen is rejected
// (GS045): only list.Freeze creates a frozen list, as a copy.
//
// Where a default is wanted, l.GetOr(i, def) and m.GetOr(k, def) return it for any T, and opt.OrZero(l.Get(i)) and
// opt.OrZeroErr(text.ParseInt(s)) return the zero value for a result (T, bool) or (T, error), but only for a T,
// whose zero value contains no nil, e.g. a number, a string, a big.Int, a decimal.Dec or a struct of such fields; for
// another T they are rejected.
//
// The same guards prove, that an error is not nil, before its method is called, and that an integer divisor is
// not zero:
//
//	if err != nil { return err.Error() }
//	if d == 0 { return 0, errors.New("no values") }
//	return sum / d, nil
//
// A guarded variable must not be assigned between the guard and its use, and not by a function literal.
//
// Package variables are bound once: they are initialized, when the program is loaded, never change and hold
// only values, which can not change: basic values, structs of such values, handles, functions and list.Frozen
// for tables. The state, which changes, is a struct, which an exported function returns as a pointer and the host
// passes back, e.g. func NewGame() *Game and func Step(g *Game, dt float64). So a call depends only on its
// arguments and the instances of a program are interchangeable.
//
// Statements: if, for in all forms, range over int32, list.List.All, Values, dict.Map.All, Keys and iterators
// (iter.Seq, iter.Seq2), switch without fallthrough, labels with break and continue, return.
//
// Not part of the subset: goroutines, channels, select, defer, recover, panic, goto, fallthrough, type switches
// and assertions, embedded fields, variadic parameters (calling list.Of(a, b) is fine), init functions, any as
// the type of a value, comparing interfaces except an error with nil and sealed interfaces, whose variants are
// all comparable, taking the address of a variable or field,
// arrays, slices, maps, len, append, make, new, indexing, slicing or ranging over strings, converting float64 to
// an integer (use num.Trunc32 and num.Round32), shifts by a variable count, method expressions and types declared
// inside functions.
//
// Numbers become strings with text.FromInt(n) and text.FromFloat(f, decimals), which rounds the same in Go and
// JavaScript, and text.GroupDigits(s, ",", ".") writes such a string with other marks, e.g. "1.234,50". Strings
// become numbers with text.ParseInt(s) and text.ParseFloat(s), which rounds to the nearest float64 in Go and
// JavaScript like strconv.ParseFloat. text.Slice(s, from, to) cuts characters out of a string.
//
// Packages of the standard library: math (without Frexp, Ldexp and the functions of int; a constant argument like
// the sign of math.IsInf(x, 0) is fine), strings (Contains, HasPrefix, HasSuffix, ReplaceAll, TrimPrefix,
// TrimSpace, TrimSuffix), errors (New) and iter. Anything else comes from the packages list, dict, opt, text,
// num, fuel, big, bin and decimal of go.wdy.de/nago/pkg/gostrict/std, whose functions never panic. In a browser,
// math.Min and math.Max follow Go also for NaN and the infinities, while math.Pow, Exp, Log and the other functions
// use Math of JavaScript and may differ from Go in the last bit, and the sign of a NaN is not defined.
//
// # Terminating profile
//
// A package with the directive //gostrict:terminating in its documentation, or every package, if the host sets
// [Program.Terminating], must also prove, that each call ends, e.g. a script, which runs on a server:
//
//   - a for loop counts with a counter, which only its post statement changes by a constant, up to a bound, which
//     is a constant or a variable, which the loop does not change, also not by a function literal, which it calls:
//     for i := int32(0); i < n; i++. The counter must not wrap around at a constant bound, e.g. a uint32 counter
//     downwards with i >= 0. For an inclusive bound, an expression as the bound and a condition like i < n && x,
//     GS040 names the rewrite, e.g. n := l.Len() before the loop and i < n, or if !(x) { break } at the beginning of
//     the body, and gostrict fix applies it, where it keeps the meaning of the loop.
//   - a range over a number, a dict.Map, a list.List or an iterator. A range over a list visits the elements, which
//     the list has, when the range starts, like a range over a slice.
//   - a loop with another condition burns fuel of package go.wdy.de/nago/pkg/gostrict/std/fuel:
//     f := fuel.New(1000); for f.Burn() && x > eps { ... }.
//   - a function calls itself only by its name with a decreasing integer parameter, which its first statement
//     checks: if n <= 1 { return 1 }; return n * Fact(n-1). Any other cycle of calls is reported, also one through
//     a function value or only of function literals.
//
// The check follows each call, which may run, before the call returns: a static call; a call of a function value or
// of a type parameter, whose core type is a function; a range over a function, which calls it, while its body is a
// function of its own with the signature of yield; the initializers of package variables; a call of a method of an
// interface and a method value of an interface or of a type parameter, which may reach each method of its name;
// and a call of a function of a header package or of the standard library, which calls its function arguments,
// unless its directive is //gostrict:calls later, e.g. ui.TBox.WithFrame and list.SortFunc, but not the action of
// ui.PrimaryButton. A call of a function value reaches the functions, which are used as values, the function
// literals and the bodies of ranges over functions of the packages, which are connected to it by imports, whose
// signature fits: in Go, a value holds only functions with an identical underlying signature, and a type parameter
// of either side may stand for any type, which makes them identical. Two functions of the same signature still count
// as possible, so call a named function instead of a function value, where a cycle is reported, which the program
// never takes. The diagnostic GS040 reports a shortest cycle through the function as text and in [Diagnostic.Cycle].
//
// # Translation
//
// Every function is translated once for each combination of type arguments, so the translated code knows the
// type of every value. Structs are JavaScript objects, which are copied on assignment like in Go. An assignment
// to an existing struct copies the fields into it, so that a pointer to it sees the change. Interfaces box the
// value with the methods of its type. A struct type, whose values the whole program never changes in place, is
// immutable: its values are shared instead of copied and all its zero values are one object, e.g. a style in a
// package variable, which many cells of a table refer to. So it is cheap to write sheet.Cell{Text: t, Style: header}
// for each cell.
//
// # Loading
//
// [LoadModules] reads the packages from trees of files, e.g. an [embed.FS] of an application or the files, which a
// language model has written into a database. It needs no Go installation: the library of the subset and the
// allowed functions of the standard library are built in as stubs, see TestStubs. [Load] reads a module from
// disk.
//
// # Header packages
//
// A package with the directive //gostrict:header in its documentation is trusted: its bodies are not checked and
// run natively in Go, the loader uses only its declarations. Only a trusted module may contain header packages,
// see [Module.Trusted], so a program, which a language model writes, uses the built-in libraries, e.g.
// go.wdy.de/nago/pkg/gostrict/lib/three, and can not bind JavaScript itself. Its boundary is checked: it exports
// only functions, whose parameters are bool, int32, uint32, int64, uint64, float64, string, big.Int, bin.Bytes, records of another package,
// lists and maps of them or functions of such values, and whose results may also be an error, and each declares
// its JavaScript binding as a function expression with the same number of parameters. A record is a plain object
// with its fields in JavaScript:
//
//	//gostrict:js (a, b) => a * b + 1
//	func Mix(a, b float64) float64 { return float64(a*b) + 1 }
//
// A header package may export handles, which refer to objects of the host, see package std/js, e.g. a THREE.Mesh,
// and constraints, which unite handles or basic types. A function may be generic over such a constraint, e.g.
// func SetPosition[T Mesh | Group](o T, x, y, z float64), and keeps a single binding, while each instantiation
// gets its own native function. A Go file of the package with //go:build !gostrict is ignored by the subset and
// may provide a Go API for native hosts, see package lib/three.
//
// A header package may also export the values of its API: records, enums, constants and variables, whose binding is
// their value in JavaScript, e.g. //gostrict:js "100%" for var Full Length. Its types may have methods with a value
// receiver, whose binding takes the receiver first, e.g. the builder methods of a view, and a function may be
// variadic, whose binding takes the arguments as an array. A sealed interface of its handles, e.g.
// type View interface{ isView() }, unites them, so that a container takes any of them, like ui.VStack(ui.Text("a"),
// ui.PrimaryButton(f)); the host receives the handle and its type. lib/ui mirrors the views of nago this way.
//
// A binding returns several results as an array and an error as null or $errors_New(message). [Generate] writes
// the functions of a header package as [Funcs], which an engine calls instead of the bindings, and [GenerateTS] the
// TypeScript declaration for a JavaScript host. Only header packages need generated code, because reflection can
// neither instantiate their generic functions nor construct their handles; a program never does. gojaengine.CheckBindings calls both implementations with edge
// cases and random values and reports, where they differ.
//
// A function of a header package may take a function of the program, e.g. the function, which renders a cell of a
// sheet. A binding receives the JavaScript function, a host in Go a [Callback], which the generated code turns into a
// Go function. The host may call it during the call, e.g. in the host function, or later between two calls of the
// instance, e.g. when a window renders the sheet, but always on the goroutine, which uses the instance. The directive
// //gostrict:calls now or //gostrict:calls later tells the check of recursion of the terminating profile, which of both
// it does: now during the call, e.g. the function of ui.TBox.WithFrame, or later only after the call returned, e.g. the
// action of a button. A function without the directive counts as now, and [HeaderCallbacks] lists them, so that a test
// of a host finds one, which misses the directive. A function, which waits for another system, e.g. a request of
// lib/net, does not take a function, but the context of package std/context as its first parameter, and returns its
// result and an error, when the wait has ended; it is no method. The directive //gostrict:zero declares, that a function, whose last
// result is a bool or an error, returns the zero value of each other result, if the bool is false or the error is not
// nil, e.g. text.ParseInt; the fix of GS033 then replaces x, _ := f() by x := opt.OrZero(f()) or opt.OrZeroErr(f()),
// which returns the same value. A function with the directive //gostrict:host instead of a binding
// is implemented only by a host in Go, e.g. the views of nago in lib/ui, so its program runs only on a server, whose
// engine refuses to load the bundle without it. Such a program may return a handle from an exported function, e.g. the
// ui.View, which the server renders.
//
// The directive //gostrict:const name[, name...] on a function of a header package names parameters of a basic type
// or an enum, whose arguments must be constants at each call: a literal, a named constant or a constant expression,
// e.g. //gostrict:const name for func Activity(name string). So a host reads them from the source at compile time
// without running the program, e.g. the steps of a process. Such a function can only be called, not used as a value,
// and the directive is not allowed on methods, because a method may also be called through an interface.
//
// # Messages
//
// A program exchanges messages with its backend, e.g. a three.js program in a browser, which synchronizes its
// state. A message is a record. The program does not send messages itself: an exported function returns a msg.Out,
// whose messages the host sends after the call. An exported function, which takes the state and a record,
// handles the messages of this type, which the backend sends at any time, see [Bundle.Handlers]. A [Session]
// couples an instance with the backend and serializes the calls like the event loop of a browser. The backend
// sends a record or a variant as it is, see [Session.Send], and receives the messages of the program with typed
// functions, see [Router] and [Handle]. Backend and program import the same package of messages, so they can not
// disagree about them. The variants of a sealed interface, which the backend decodes, are registered once with
// [Variants].
//
// The fields of a record are bool, int32, uint32, int64, uint64, float64, string, bin.Bytes, named types of them like enums, list.List and
// dict.Map of such values and other records; opt.Option, pointers, functions and interfaces stay inside the program.
// A message may also be a sealed interface, whose variants are records: msg.Out[messages.Event] sends any variant,
// and a handler of the interface receives each of them:
//
//	func OnMessage(s *Store, m messages.Incoming) msg.Out[messages.Event] {
//		switch m := m.(type) {
//		case messages.Payment, messages.Refund:
//			...
//		}
//		return msg.New[messages.Event]()
//	}
//
// An exported function, which is no handler, may take any parameters of these types besides the state, e.g.
// func AddItem(s *Store, sku string, qty int32). Like in Go, a function still ends with a return after an
// exhaustive switch.
//
// # Programs in the browser
//
// The components threejs and canvas2 of nago run a program in the browser, see package presentation/ui/program.
// It draws with the libraries go.wdy.de/nago/pkg/gostrict/lib/three or lib/canvas, which bind three.js and the 2D
// context of a canvas. The component calls the exported functions, which it is told, e.g. Init, which returns the
// state, Resize with the size of the canvas and Frame with the time in seconds in each animation frame:
//
//	func Init(n int32) *Game
//	func Resize(g *Game, width, height float64)
//	func Frame(g *Game, t float64) msg.Out[messages.Score]
//
// Events of the host are records, which go to handlers like the messages of the backend: input.Event of package
// lib/input for the pointer, the wheel and the keys, and asset.Loaded and asset.Failed of package lib/asset for
// images, textures, models and sounds, which canvas.LoadImage, three.LoadTexture, three.LoadModel and three.LoadAudio
// load. A handler runs between two frames, so it changes the state, which the next frame draws:
//
//	func OnInput(g *Game, e input.Event) {
//		if e.Type == input.KeyDown && e.Code == "Space" {
//			g.Jump = true
//		}
//	}
//
// A handler is found by its signature, not by its name: an exported function, which takes the state and a record,
// handles this record, and only one function may handle a record. A handler, like any exported function, may
// return msg.Out results, e.g. OnInput sends a finished stroke, also several of different types. A record may
// have no fields, e.g. type Clear struct{}. The state may hold handles, e.g. a canvas.Image or a three.Mesh, and
// a message package is a plain package of records, which the backend imports as well.
//
// A table, which never changes, is a package variable of list.Frozen:
//
//	var palette = list.Freeze(list.Of[uint32](0xff0000ff, 0x00ff00ff))
//
// A program, which needs the state of its backend, asks for it in Init, e.g. by returning (*Game,
// msg.Out[messages.Hello]), because the messages of a broken connection are lost.
//
// # Whole programs
//
// [LoadRoots] loads many packages as one program, e.g. all scripts of an application, which call each other by
// importing each other. The exported functions of the roots are its entry points, e.g. "example.com/scripts/crm/
// read.Main", which take and return records, lists, maps, basic values and states, but no sealed interfaces, whose
// methods would bring code of the caller into the callee. The compiler calls an [Aspect] of the host around each
// entry point: when the host calls it and when another package calls it, also through a function value, but not
// within its own package. So the host keeps a frame of each call, e.g. with the rights of the callee and a
// transaction of its area, which its header functions use, while the program neither sees nor bypasses it. A
// denied call or another failure of the host, see [Abort], ends the whole call, which the program can not catch,
// and the aspect exits each frame with the error. A denial, which the host marks with [AsResult], is instead the
// error result of the denied entry point with zero values, whose lists and maps are empty, if its last result is an
// error: its caller handles it like an error, which the entry point returned, while the body and the exit of the
// entry point do not run. A function of the host may end the entry point, in which it runs, in the same way with
// [ReturnError], after which the aspect exits it with the error. Imports have no cycles, so the depth of the frames
// is bounded by the program itself. The host may exclude an exported function of a root from the entry points with
// [Program.NoEntry], e.g. a function, which it generates into a script beside its entry point and which only calls
// functions of header packages in the frame of its caller: neither the host nor the aspect sees it, it may take and
// return any value, and a call runs in the frame of its caller like a call of a function of a package, which is no
// root. No source can exclude a function; what is an entry point stays a decision of the host.
//
// [CompileWhole] checks the whole program once, and [Whole.Bundle] translates a bundle for some entry points, which
// contains only what they reach. A changed script is a new whole program, while running calls keep their bundles.
//
// # Caching
//
// A [Cache] compiles a program once per hash of its sources and keeps the most recently used bundles. A bundle
// contains only the parts of the runtime, which it uses, and has a [Bundle.Hash], under which an engine caches
// its compiled form and a browser may cache it forever.
//
// # Coverage
//
// With [Program.Coverage], the bytecode for package engine/vm counts, how often each statement runs, e.g. for the tests
// of a host, see [Coverage]. Without it the bytecode is the same as ever.
//
// # Engines
//
// An [Engine] executes a [Bundle] behind a neutral interface, so an application may replace goja by another
// engine. The values, which cross the boundary, are those of [ValueKind]. The native engine executes the Go code
// itself, whose functions native.Reflect adapts, and is the reference in tests. Exported functions take and
// return records, which are structs of exported fields of these values, lists and maps of them, sealed interfaces,
// whose variants are records, and states, which the host holds as opaque tokens. [Bundle.Records] and
// [Bundle.Unions] describe them, e.g. for a form of the input of a use case. A handler of a sealed interface
// receives each of its variants as a message. [Call] calls the exported functions with the values of Go in any
// engine and converts them by reflection, see [ToNeutral], [Pool] spreads concurrent calls over instances and
// [Bundle.Expect] checks the signature, which an application requires of a program. In goja, many bundles may
// share one runtime, because a program of the subset can not reach the globals of JavaScript.
//
// An error, which the program creates with errors.New or a function of the library like text.ParseInt, keeps the
// line of the call: goja and the vm return it as a [ProgramError], also to [Aspect.Exit], whose file and line
// [ErrorPos] tells, e.g. to show the failing line of a script, from the table [Bundle.Positions]. The native engine,
// the browser, the bindings and the host create errors without a position, and errors compare only by their message.
// The vm keeps the position of each call of a function of a header package in the same table: during the call, the
// function of the host asks [CallSite] for the line, which names it, e.g. before it aborts the call with [Abort],
// which leaves the error of the abort unchanged, and [InCallback], whether it runs within a callback, where it may not
// end its entry point with [ReturnError]. goja and the native engine report neither.
//
// The engine of package engine/vm needs no JavaScript: the compiler translates each bundle also into register bytecode,
// see [Bundle.VM], whose values keep their types and whose structs live in registers. All instances of a bundle share
// its program and its package variables, so an instance costs about a kilobyte; a variable, whose initialization calls
// a function of the host, e.g. three.NewScene, belongs to each instance like in goja. Each function of a header package
// needs a function of the host in Go, which [Generate] writes, also for the variables of the package; a binding of
// JavaScript is not used. Its callbacks are a [FastCallback], which the generated adapters call without neutral values.
// A whole program runs with its [Aspect] like in goja. In vm and goja, a list.List[float64] or list.List[int64] crosses
// the boundary of a header package also as a []float64 or []int64, without a value of its own for each element, see
// [ValueList].
//
// Floating point is not exact across engines: JavaScript rounds every operation, while Go may fuse a
// multiplication and an addition into one instruction, e.g. on arm64, and other targets like a GPU may differ
// more. The native performance matters more than equal bits, so floats agree only approximately, see
// [CloseValues]. Integers, strings and the control flow agree exactly.
package gostrict
