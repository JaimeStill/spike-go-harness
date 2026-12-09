// Package sandbox runs a command that the kernel holds, with everything it starts, to a set of limits.
// Landlock limits files, signals, and access to other processes, and a system-call filter limits sockets.
//
// The package imports the standard library and golang.org/x/sys/unix.
//
// Its exported identifiers:
//
//   - [Limits] say what a command may reach, and [Place] is one place closed to it; [Limits.Fixed] returns
//     the directories whose entries a command can't change.
//   - [Command] is a command to run; [Command.Start] runs it.
//   - [Run] is a command that was started; [Run.Wait] returns its [Result], [Run.Done] says when nothing of
//     it is left, and [Run.Stop] ends it and all its descendants.
//   - [Attach] returns the Run that another process started.
//   - [ErrLost] is the error of a run whose result can't be known.
//   - [Check] says why this machine can't hold a command to its limits.
//   - [Kernel] is what Check needs of a machine; [Host] reads this machine's, and [Kernel.Check] judges it.
package sandbox
