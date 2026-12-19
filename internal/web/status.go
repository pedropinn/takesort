package web

// Status is the lifecycle of a File (and of its ImportEntry) in the queue.
type Status string

const (
	StatusUnstable Status = "unstable" // still being copied into the inbox
	StatusPending  Status = "pending"  // stable, waiting for review
	StatusQueued   Status = "queued"   // confirmed, waiting to be imported
	StatusMoving   Status = "moving"   // import in progress (journaled)
	StatusDone     Status = "done"     // imported or deleted
	StatusError    Status = "error"    // needs review
	StatusMissing  Status = "missing"  // source vanished during recovery
)

// EditStatus is the lifecycle of a queued metadata date edit.
type EditStatus string

const (
	EditQueued  EditStatus = "queued"
	EditWriting EditStatus = "writing"
	EditDone    EditStatus = "done"
	EditError   EditStatus = "error"
)

// deleteDestination marks files that are removed instead of imported.
const deleteDestination = "DELETE"
