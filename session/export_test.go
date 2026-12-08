//go:build unix

package session

func SetCurrentUser(user func() int) { currentUser = user }
