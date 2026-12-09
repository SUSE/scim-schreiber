package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/h2non/gock"
	"github.com/josegomezr/scim-schreiber-ldap/internal/msgraph"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

import _ "embed"

const (
	testTenantDomain = "example.com"
)

//go:embed testdata/expectations/users/create-user.json
var createUserResponse string

//go:embed testdata/expectations/users/get-user.json
var getUserResponse string

//go:embed testdata/expectations/users/all-users.json
var allUsersResponse string

//go:embed testdata/expectations/users/filter-users.json
var filterUsersResponse string

//go:embed testdata/expectations/users/replace-user.json
var replaceUserResponse string

type SCIMUserTestSuite struct {
	suite.Suite
	server http.Handler
}

func (suite *SCIMUserTestSuite) SetupSuite() {
	t := suite.T()

	client, err := createMsGraphClient(func(cfg *msgraph.Config) {
		cfg.TenantId = testTenantId
		cfg.TenantDomain = testTenantDomain
	})
	require.NoError(t, err)

	defer gock.Off()
	suite.mockToken()
	require.NoError(t, client.NegotiateAccessToken())

	s, err := createSCIMServer(Config{}, client)
	require.NoError(t, err)

	suite.server = s
}

func (suite *SCIMUserTestSuite) TestCreateUser() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/", "no-users.json").MatchParam("$filter", "userPrincipalName eq 'jdoe@example.com'")
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/users/").
		MatchType("json").
		File(filepath.Join(".", "testdata", "expectations", "users", "create-user-request.json")).
		Reply(http.StatusCreated).
		File(suite.stub("create-user-response.json"))

	response := suite.request(t, http.MethodPost, "/Users", suite.requestFile(t, "create-user.json"))

	assert.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, createUserResponse, response.Body.String())
}

func (suite *SCIMUserTestSuite) TestCreateUserAlreadyExists() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/", "filter.json").MatchParam("$filter", "userPrincipalName eq 'jdoe@example.com'")

	response := suite.request(t, http.MethodPost, "/Users", suite.requestFile(t, "create-user.json"))

	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestCreateUserUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/", "no-users.json").MatchParam("$filter", "userPrincipalName eq 'jdoe@example.com'")
	gock.New(msGraphHost).Post(msGraphPrefix + "/users/").Reply(http.StatusBadRequest)

	response := suite.request(t, http.MethodPost, "/Users", suite.requestFile(t, "create-user.json"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestGetUser() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/"+testUserId, "get-user.json")

	response := suite.request(t, http.MethodGet, "/Users/"+testUserId, nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, getUserResponse, response.Body.String())
}

func (suite *SCIMUserTestSuite) TestMissing() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Get(msGraphPrefix + "/users/" + testUserId).Reply(http.StatusNotFound)

	response := suite.request(t, http.MethodGet, "/Users/"+testUserId, nil)

	assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestGetAllUsers() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/", "list-users-page-1.json").MatchParam("$top", "100")
	suite.mockOk(t, msGraphPrefix+"/users/", "list-users-page-2.json").MatchParam("$skiptoken", "page2")

	response := suite.request(t, http.MethodGet, "/Users", nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, allUsersResponse, response.Body.String())
}

func (suite *SCIMUserTestSuite) TestFilterUsers() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/users/", "filter.json").MatchParam("$filter", "userPrincipalName eq 'jdoe@example.com'")

	response := suite.request(t, http.MethodGet, "/Users?filter="+url.QueryEscape(`userName eq "jdoe"`), nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, filterUsersResponse, response.Body.String())
}

func (suite *SCIMUserTestSuite) TestGetAllUsersUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Get(msGraphPrefix + "/users/").Reply(http.StatusForbidden)

	response := suite.request(t, http.MethodGet, "/Users", nil)

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestReplaceUser() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/users/" + testUserId).
		MatchType("json").
		File(filepath.Join(".", "testdata", "expectations", "users", "replace-user-request.json")).
		Reply(http.StatusNoContent)
	suite.mockOk(t, msGraphPrefix+"/users/"+testUserId, "replaced-user.json")

	response := suite.request(t, http.MethodPut, "/Users/"+testUserId, suite.requestFile(t, "replace-user.json"))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, replaceUserResponse, response.Body.String())
}

func (suite *SCIMUserTestSuite) TestReplaceUserUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Patch(msGraphPrefix + "/users/" + testUserId).Reply(http.StatusBadRequest)

	response := suite.request(t, http.MethodPut, "/Users/"+testUserId, suite.requestFile(t, "replace-user.json"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestPatchUser() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)

	request, _ := http.NewRequest(http.MethodPatch, "/Users/"+testUserId, strings.NewReader(`
		{
		  "schemas": [
			"urn:ietf:params:scim:api:messages:2.0:PatchOp"
		  ],
		  "Operations": [
			{
			  "op": "replace", "path": "displayName", "value": "Jane Doe"
			}
		  ]
		}
	`))

	response := httptest.NewRecorder()
	suite.server.ServeHTTP(response, request)

	assert.Equal(t, http.StatusNotImplemented, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

// Deleting a user that still exists is not tested: DeleteUser waits up to 7 x 5 seconds
// for Microsoft Graph to rename the user (see TODO).
func (suite *SCIMUserTestSuite) TestDeleteUser() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Delete(msGraphPrefix + "/directory/deletedItems/" + testUserId).Reply(http.StatusNotFound)
	gock.New(msGraphHost).Get(msGraphPrefix + "/users/" + testUserId).Reply(http.StatusNotFound)

	response := suite.request(t, http.MethodDelete, "/Users/"+testUserId, nil)

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func TestSCIMUserTestSuite(t *testing.T) {
	suite.Run(t, new(SCIMUserTestSuite))
}

func (suite *SCIMUserTestSuite) request(t *testing.T, method string, path string, body *os.File) *httptest.ResponseRecorder {
	var request *http.Request
	if body == nil {
		request, _ = http.NewRequest(method, path, nil)
	} else {
		request, _ = http.NewRequest(method, path, body)
	}

	response := httptest.NewRecorder()
	suite.server.ServeHTTP(response, request)
	return response
}

func (suite *SCIMUserTestSuite) requestFile(t *testing.T, name string) *os.File {
	file, err := os.Open(filepath.Join(".", "testdata", "requests", "users", name))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, file.Close())
	})
	return file
}

func (suite *SCIMUserTestSuite) stub(name string) string {
	return filepath.Join(".", "testdata", "stubs", "users", name)
}

func (suite *SCIMUserTestSuite) mockOk(t *testing.T, path string, responseFile string) *gock.Request {
	request := gock.New(msGraphHost).Get(path)
	request.Reply(http.StatusOK).File(suite.stub(responseFile))
	return request
}

func (suite *SCIMUserTestSuite) mockToken() {
	gock.New("https://login.microsoftonline.com").
		Post("/" + testTenantId + "/oauth2/v2.0/token").
		Reply(http.StatusOK).
		File(suite.stub("token.json"))
}
