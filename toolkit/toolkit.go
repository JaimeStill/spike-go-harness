package toolkit

import (
	"fmt"
	"slices"

	"github.com/JaimeStill/spike-go-harness/tool"
)

// Permissions say what the toolkit's tools may reach. The zero value leaves reads open outside the places
// that are always restricted, writes only in the session's own space, and the network off.
//
// Each path is absolute, or is ~ or starts with ~/ for the home directory as New finds it. Any other
// path is refused, since it could mean the host's working directory or the session's space. A path
// stands for a place: what it names and everything below it.
//
// They hold the file tools and the commands alike, except for what Files and Command say and for this:
//
//   - Commands are held more tightly beside a restricted place, as Write says.
//   - A command can read /proc, which the file tools refuse. It shows any process's command line and
//     status, but no environment, memory, or open file of a process the command didn't start.
//   - A command can change the permissions, timestamps, and extended attributes of any file the user owns,
//     a restricted one included, though it can't change what a restricted file holds.
//   - A command can list the names in a restricted directory, and read a restricted file through a hard
//     link made before it started.
//
// Whatever a tool can read, the model can, and so the model's provider gets it. That includes a secret in
// a place nobody restricted, such as a project's .env.
type Permissions struct {
	// Restrict names places that no tool may read, write, or delete, beyond those always restricted: the
	// ones Credentials lists, agent in the home directory, and the directory that holds the session's
	// space beside the other sessions'. Restrict wins over Write.
	//
	// A path needn't exist: the place is restricted from the moment it does. When the path is a link, or
	// passes through one, three places are restricted: the path itself, where it led when New ran, and
	// where it leads as each call starts. A place is also matched by its identity, so another mount of the
	// same directory is restricted too, and for the file tools a hard link to the same file is as well.
	//
	// The session's own space stays open when a restricted place is the space or holds it, as a Restrict
	// on every session's location does. A restricted place below the space is restricted.
	Restrict []string
	// Write names directories the tools may write and delete in, beyond the session's space. Each must
	// exist when New runs. When the path is a link, or passes through one, the place is where it led then,
	// and pointing the link elsewhere later permits nothing new. The directory itself can't be deleted.
	//
	// Commands are held more tightly than the file tools where a restricted place is inside a Write place,
	// since the kernel permits adding and removing names only in a whole tree. In each directory from the
	// Write place down to the one that holds the restricted place, a command can't create, delete, or
	// rename an entry, though it can change the files already there and work freely in the other
	// directories. With ~/project in Write and ~/project/.env in Restrict, a command can't make a file
	// directly in ~/project. Naming the directories a command works in, rather than the one above them,
	// avoids this.
	Write []string
	// Network is whether a command may open internet sockets. With it off, the default, a command opens
	// none. With it on, every address is in reach, those of this machine's own services included. Either
	// way a command can't reach a Unix socket, such as those of Docker, systemd, D-Bus, and ssh-agent. The
	// file tools use no network.
	//
	// With it on, a command can also send what it can read to any of those addresses.
	Network bool
	// Env names variables of the host's environment that commands get beyond the basic ones, such as
	// GOPATH. Each is a name alone, of letters, digits, and underscores, with no value. The value is read
	// as each command starts, and a name the host's environment doesn't have then is left out. Nothing
	// else of the host's environment reaches a command.
	//
	// These are the basic ones. Env wins over them: naming one that the host has gives commands the host's
	// value.
	//
	//   - PATH, from the host, or /usr/local/bin:/usr/bin:/bin when the host has none.
	//   - LANG, from the host, or C.UTF-8; and LC_ALL, LC_CTYPE, and TZ, where the host has them.
	//   - HOME, the home directory as New finds it, so ~ means the same as it does here.
	//   - USER and LOGNAME, the current user's name; SHELL, the shell that runs the command; and TERM, dumb.
	//   - TMPDIR, .tmp in the session's space.
	//   - XDG_CACHE_HOME, .cache in the session's space, which Go's build cache, pip, and many others
	//     follow; and npm_config_cache, .cache/npm there, since npm doesn't.
	//
	// Downloaded packages that a program keeps elsewhere in the home directory, such as Go's modules in
	// ~/go/pkg/mod and cargo's crates in ~/.cargo/registry, are read from there and not moved. A command
	// can add to them only where Write names them.
	Env []string
	// Libraries names the sites that the host's viewer lets an HTML page load libraries from once the person
	// runs the page's scripts. It opens nothing to a tool. With none, the default, save_artifact tells the
	// model that a page loads nothing from outside its file. With some, it names them to the model, and its
	// note leaves out what they cover, as "Pages" in Artifacts describes.
	//
	// Each is the start of a URL, such as https://cdnjs.cloudflare.com/ajax/libs/: https, a host, perhaps
	// with a port, and at most a path, with no user, query, fragment, wildcard, or . or .. segment, and
	// with any character that a URL escapes already escaped. It stands for that path and everything below it.
	Libraries []string
}

// Toolkit is the standard tools under one Permissions. New makes one, which any number of agents and
// sessions may share.
type Toolkit struct {
	places    places
	network   bool
	env       []string
	libraries libraries
	jobs      jobs
}

// New returns the toolkit that permissions govern. It fails when the home directory isn't known, since
// the credentials in it couldn't be restricted, when a path, a variable's name, or a library's site isn't
// one Permissions takes, and when a Write place isn't a directory that exists. It changes nothing.
func New(permissions Permissions) (*Toolkit, error) {
	if err := checkEnv(permissions.Env); err != nil {
		return nil, fmt.Errorf("toolkit: %w", err)
	}
	allowed, err := newLibraries(permissions.Libraries)
	if err != nil {
		return nil, fmt.Errorf("toolkit: %w", err)
	}
	found, err := newPlaces(permissions)
	if err != nil {
		return nil, fmt.Errorf("toolkit: %w", err)
	}
	return &Toolkit{places: found, network: permissions.Network, env: slices.Clone(permissions.Env), libraries: allowed}, nil
}

// Files returns the six file tools: fs_read, fs_list, fs_search, fs_write, fs_edit, and fs_delete. They
// need no installed program and no support from the kernel. Each names its path argument as its key. The
// first three declare that they are read-only and replay-safe, and the others that they are confined,
// fs_delete being destructive too. Each panics when its Call has no Scratch.
//
// # Paths
//
// A relative path is in the session's space, and ~ is the home directory. Before policy sees a path, it
// is cleaned as text: ~ is expanded, .. removes the name before it, and an omitted path is the space. No
// link is resolved then, and one file may still have several spellings, so a host that must close a
// place uses Restrict, not a policy rule on a path.
//
// A tool reaches a path one name at a time from a directory it holds open, resolves each link itself,
// and confirms that what it opened is what it judged. It then works in the directory it holds. So a link
// can't lead past a permission, even one swapped in while the call runs. A directory on the way must be
// readable, not only searchable, unless the path is in the space.
//
// The tools refuse /proc, and /dev/fd, by every route, since they run in the host's own process, whose
// environment and open files are there. On Linux they refuse a proc filesystem mounted anywhere. They
// open only regular files and directories, and never a named pipe, a socket, or a device.
//
// # Limits
//
//   - A directory below a restricted one that is mounted elsewhere, and a hard link to a file inside a
//     restricted directory, are not recognized.
//   - A restricted place's own name shows when the directory that holds it is listed.
//   - Where the filesystem ignores case, as on macOS and Windows, a Write place must be spelled as it is
//     on disk, or the write is refused. A restricted place is matched however it is spelled, except that
//     one that doesn't exist yet is matched in any case but in one Unicode form.
//   - On Windows, only paths on a drive letter are opened, and no junction is followed.
//   - On Plan 9 and js, where an os.Root holds a name and not a directory, a swap while a call runs isn't
//     always caught.
//
// # Writing
//
// fs_write and fs_edit write a new file beside the old one and rename it over it, so a reader sees one
// or the other, and another hard link to the old file keeps the old content. The new file keeps the old
// one's permission bits, but not its owner, its access lists, or its extended attributes. A crash can
// leave the new file behind, named .fs-*.tmp. None of the three is replay-safe, since what they changed
// may have changed again before the rerun.
func (t *Toolkit) Files() tool.List {
	return tool.List{
		t.readTool(), t.listTool(), t.searchTool(),
		t.writeTool(), t.editTool(), t.deleteTool(),
	}
}
