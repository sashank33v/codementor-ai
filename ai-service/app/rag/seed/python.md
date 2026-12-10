# Mutable defaults
Python evaluates default argument expressions when a function is defined, not every time it is called. A mutable list used as a default may accumulate changes between calls. Prefer a None sentinel and create a fresh list inside the function when no list is provided. This makes each invocation independent.

# Generators and iteration
A generator function contains yield and produces values lazily. Iterating resumes execution until the next yield or termination. Generators can process streams without materializing the entire sequence, but a generator is generally consumed once. Use a context manager or explicit cleanup when iteration owns external resources.

# Context managers
The with statement enters and exits a context manager around a block. For a file object it arranges closure even if an exception occurs. The enter method supplies the resource and the exit method receives exception information. Do not suppress exceptions accidentally. Use asynchronous context managers for resources that require awaited cleanup.

# Exceptions
Catch specific exception types around the operations you can handle. Use finally for cleanup that must happen on both success and failure. Raising an exception with a cause retains useful debugging context. Avoid catching every exception and returning a fake successful result.
