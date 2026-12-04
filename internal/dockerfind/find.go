// Package dockerfind finds a container by its exact name, the one lookup the sandbox boxes and
// the local model sidecars share.
package dockerfind

import (
	"context"
	"slices"

	"github.com/moby/moby/client"
)

// Lister is the one call of the moby client that FindByName makes.
type Lister interface {
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
}

// FindByName returns the ID of the container named name, stopped ones included, or "" when none
// exists. Docker's name filter is a regular expression over every name, so the anchored filter
// only narrows the list and the exact comparison decides.
func FindByName(ctx context.Context, lister Lister, name string) (string, error) {
	res, err := lister.ContainerList(ctx, client.ContainerListOptions{
		All:     true,
		Filters: make(client.Filters).Add("name", "^/"+name+"$"),
	})
	if err != nil {
		return "", err
	}
	for _, c := range res.Items {
		if slices.Contains(c.Names, "/"+name) {
			return c.ID, nil
		}
	}
	return "", nil
}
