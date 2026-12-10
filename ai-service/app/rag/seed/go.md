# Mutex and shared state
A Go goroutine can run concurrently with other goroutines. If two goroutines write the same variable without synchronization, the program has a data race. A sync.Mutex protects shared state by making the critical section mutually exclusive. Lock before accessing the protected variable and unlock when the operation completes. Keep the critical section small. A mutex must not be copied after its first use. The race detector can help discover races in paths exercised by tests; it does not prove their absence.

# Channels and cancellation
Channels transfer typed values between goroutines. Sending on an unbuffered channel blocks until a receiver is ready. A buffered channel permits sends while capacity remains. The sender normally owns closing the channel. A context carries cancellation and deadlines across call boundaries. Use select to wait for a channel operation or ctx.Done(), and arrange for workers to return when cancellation is requested.

# Slices and backing arrays
A slice describes a portion of an underlying array using a pointer, length and capacity. Appending within capacity can mutate the shared backing array; appending beyond capacity can allocate a replacement. Assign the result of append back to the slice. Copy into an independent slice when later mutations should not affect the original. A nil slice has zero length and capacity and can be appended to.

# Error handling
Go errors are values. Check an error before consuming a result that depends on the operation. Wrap an error using fmt.Errorf with %w when callers need to inspect the cause using errors.Is or errors.As. Avoid logging sensitive values. At service boundaries map internal errors to stable public responses and record sanitized diagnostic information.
