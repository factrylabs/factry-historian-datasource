package datasource

import "github.com/pkg/errors"

// error consts
var (
	ErrorMessageInvalidJSON              = errors.New("could not parse json")
	ErrorMessageInvalidURL               = errors.New("invalid url. Either empty or not set")
	ErrorInvalidResourceCallQuery        = errors.New("invalid resource query")
	ErrorFailedUnmarshalingResourceQuery = errors.New("failed to unmarshal resource query")
	ErrorMessageMissingCredentials       = errors.New("no token")
	ErrorMessageNoOrganization           = errors.New("no organization selected")
)
