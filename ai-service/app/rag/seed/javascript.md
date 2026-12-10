# Promises and async functions
A JavaScript async function returns a promise. Await pauses the continuation of the async function until the awaited value settles; it does not block the entire event loop. Handle rejected promises with try/catch around awaited operations or with a rejection handler. Independent asynchronous tasks may be started together and awaited using Promise.all when appropriate.

# Closures and lexical scope
A closure retains access to the lexical environment in which its function was created. Functions returned from another function can therefore access variables from the outer invocation. Block-scoped let declarations create separate bindings where specified, while var has function scope. Prefer explicit scope and avoid accidental shared mutable state.

# Strict equality
The strict equality operator === compares operands without the coercion used by loose equality. Objects are compared by identity rather than structural contents. NaN is not strictly equal to itself; Number.isNaN is useful for checking numeric NaN. Use consistent types at API boundaries.

# Event loop
JavaScript executes synchronous work on the current call stack. Asynchronous completions schedule callbacks or promise continuations. Promise reactions are microtasks and are processed at the relevant microtask checkpoint before proceeding to another task. Long synchronous computation can delay timers and user interaction even when other operations are asynchronous.
