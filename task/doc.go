// Package task runs the background tasks of one answer: work a tool starts from its call, so the
// call's output can answer before the work ends, and whose items are delivered to the model ahead
// of a later call. An answer's tasks are one group, and none outlives the answer. A tool starts a
// task from its call's context; an agent makes the group and drives it. A tool can also register a
// function that the answer runs as it ends, for what isn't a task.
//
// The package imports the standard library and go-ai alone.
//
// Its exported identifiers:
//
//   - [Start] starts a task of the answer its context belongs to.
//   - [Cleanup] registers a function to run as the answer its context belongs to ends.
//   - [ErrLimit] is the error a start beyond the answer's limit matches.
//   - [Group] is the tasks of one answer; [NewGroup] makes one and the context that belongs to it.
//   - [Options] are a group's limit and its callback on each task's end.
//   - [Group.State] reports how many tasks run and whether items are ready.
//   - [Group.Take] takes the ready items.
//   - [Group.Wait] waits for items, a wake, or the end of every task.
//   - [Group.Settle] waits for every task to end and takes the ready items.
//   - [Group.Clean] runs the registered functions and waits for them.
//   - [Group.Stop] cancels the tasks, waits for them to end, and cleans.
package task
