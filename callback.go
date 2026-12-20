package z01auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"

	"github.com/xySaad/z01auth/graphql/gqlgen"
	"golang.org/x/oauth2"
)

var ErrMultipleUsers = fmt.Errorf("Found multiple users with the same gitea id")
var ErrUserNotFound = fmt.Errorf("Found no user with the given gitea id")

// ErrChallengeNotFound means no user has the challenge in their profile (yet).
var ErrChallengeNotFound = errors.New("no user completed the challenge")

// ErrMultipleChallengeUsers means the challenge is present in more than one user's profile,
// so it can't be attributed to a single candidate.
var ErrMultipleChallengeUsers = errors.New("found multiple users with the same challenge")

func determineRole(user gqlgen.GetPublicUserPublicUserUser_public_view) CandidateRole {
	if len(user.Module) > 0 {
		return CandidateRole_TALENT
	}
	if len(user.PiscineGo) > 0 {
		return CandidateRole_POOLER
	}

	return CandidateRole_NONE
}

func (c *Config) Exchange(ctx context.Context, code string, opts ...oauth2.AuthCodeOption) (*oauth2.Token, error) {
	return c.config.Exchange(ctx, code, opts...)
}
func (c *Config) FetchCandidateId(token *oauth2.Token) (int, error) {
	client := c.config.Client(context.Background(), token)
	resp, err := client.Get(giteaEndpoint("/api/v1/user"))
	if err != nil {
		return -1, err
	}
	defer resp.Body.Close()
	giteaUser := &GiteaUser{}
	err = json.NewDecoder(resp.Body).Decode(giteaUser)
	if err != nil {
		return -1, err
	}

	return giteaUser.ID, nil
}

// FetchCandidateIdByChallenge returns the gitea id of the user whose profile contains the challenge
// (profile.libraone.challenges). It returns ErrChallengeNotFound when no user has it yet
// and ErrMultipleChallengeUsers when more than one does.
func (c *Config) FetchCandidateIdByChallenge(challenge string) (int, error) {
	if challenge == "" {
		return -1, ErrChallengeNotFound
	}

	resp, err := gqlgen.GetPublicUserByChallenge(context.Background(), c.graphqlClient, challenge)
	if err != nil {
		return -1, err
	}

	switch len(resp.User_public_view) {
	case 0:
		return -1, ErrChallengeNotFound
	case 1:
		return resp.User_public_view[0].GiteaId, nil
	default:
		return -1, ErrMultipleChallengeUsers
	}
}

func (c *Config) FetchCandidate(token *oauth2.Token) (*Candidate, error) {
	client := c.config.Client(context.Background(), token)
	resp, err := client.Get(giteaEndpoint("/api/v1/user"))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gitea user request failed with status %d", resp.StatusCode)
	}
	giteaUser := &GiteaUser{}
	err = json.NewDecoder(resp.Body).Decode(giteaUser)
	if err != nil {
		return nil, err
	}

	publicUser, err := gqlgen.GetPublicUser(context.Background(), c.graphqlClient, giteaUser.ID)
	if err != nil {
		return nil, err
	}
	json.NewEncoder(os.Stdout).Encode(publicUser)
	if len(publicUser.PublicUser) > 1 {
		return nil, ErrMultipleUsers
	}
	if len(publicUser.PublicUser) == 0 {
		return nil, ErrUserNotFound
	}
	user := publicUser.PublicUser[0]

	candidate := &Candidate{
		GiteaID:        giteaUser.ID,
		AvatarURL:      giteaUser.AvatarURL,
		Description:    giteaUser.Description,
		GiteaLogin:     giteaUser.Login,
		Role:           determineRole(user),
		GraphqlLogin:   user.Login,
		PlatformAccess: user.CanAccessPlatform,
		Campus:         user.Campus,
		GraphqlId:      user.Id,
	}
	return candidate, nil
}

// FetchCandidateByGiteaID builds a Candidate from the GraphQL engine only,
// for callers that already know the candidate's Gitea id but hold no Gitea
// token for it. Fields that can only be read from Gitea with the user's own
// token (AvatarURL, Description, GiteaLogin) are left empty.
func (c *Config) FetchCandidateByGiteaID(giteaID int) (*Candidate, error) {
	publicUser, err := gqlgen.GetPublicUser(context.Background(), c.graphqlClient, giteaID)
	if err != nil {
		return nil, err
	}
	switch len(publicUser.PublicUser) {
	case 0:
		return nil, ErrUserNotFound
	case 1:
	default:
		return nil, ErrMultipleUsers
	}
	user := publicUser.PublicUser[0]
	if user.GithubId != giteaID {
		return nil, fmt.Errorf("graphql returned user with gitea id %d, expected %d", user.GithubId, giteaID)
	}

	return &Candidate{
		GiteaID:        giteaID,
		Role:           determineRole(user),
		GraphqlLogin:   user.Login,
		PlatformAccess: user.CanAccessPlatform,
		Campus:         user.Campus,
		GraphqlId:      user.Id,
	}, nil
}

func (c *Config) AuthCodeURL(state string, opts ...oauth2.AuthCodeOption) string {
	return c.config.AuthCodeURL(state, opts...)
}
