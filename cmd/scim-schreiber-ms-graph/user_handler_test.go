package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/h2non/gock"
	"github.com/josegomezr/scim-schreiber-ldap/internal/msgraph"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

const (
	testTenantDomain = "example.com"
	testUserName     = "jdoe"
	testUserUPN      = testUserName + "@" + testTenantDomain
)

const createUserRequest = `
	{
	  "schemas": ["urn:ietf:params:scim:schemas:core:2.0:User"],
	  "userName": "jdoe",
	  "externalId": "ext-1",
	  "name": {"givenName": "John", "familyName": "Doe"},
	  "displayName": "John Doe",
	  "active": true
	}
`

// What the handler sends to Microsoft Graph for createUserRequest
var msGraphUserRequest = map[string]any{
	"givenName":             "John",
	"surname":               "Doe",
	"displayName":           "John Doe",
	"mailNickname":          testUserName,
	"userPrincipalName":     testUserUPN,
	"accountEnabled":        true,
	"onPremisesImmutableId": "ext-1",
}

// What Microsoft Graph returns for the user
var msGraphUser = map[string]any{
	"id":                    testUserId,
	"givenName":             "John",
	"surname":               "Doe",
	"displayName":           "John Doe",
	"mailNickname":          testUserName,
	"userPrincipalName":     testUserUPN,
	"accountEnabled":        true,
	"onPremisesImmutableId": "ext-1",
}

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
	suite.mockListUsers(`userPrincipalName eq 'jdoe@example.com'`)
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/users/").
		MatchType("json").
		JSON(msGraphUserRequest).
		Reply(http.StatusCreated).
		JSON(map[string]any{"id": testUserId})

	response := suite.request(http.MethodPost, "/Users", createUserRequest)

	assert.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testUserId, body["id"])
	assert.Equal(t, testUserName, body["userName"])
	assert.Equal(t, "ext-1", body["externalId"])
}

func (suite *SCIMUserTestSuite) TestCreateUserAlreadyExists() {
	t := suite.T()

	defer gock.Off()
	suite.mockListUsers(`userPrincipalName eq 'jdoe@example.com'`, msGraphUser)

	response := suite.request(http.MethodPost, "/Users", createUserRequest)

	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestCreateUserUpstreamError() {
	t := suite.T()

	defer gock.Off()
	suite.mockListUsers(`userPrincipalName eq 'jdoe@example.com'`)
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/users/").
		Reply(http.StatusBadRequest)

	response := suite.request(http.MethodPost, "/Users", createUserRequest)

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestGetUser() {
	t := suite.T()

	defer gock.Off()
	suite.mockGetUser(http.StatusOK)

	response := suite.request(http.MethodGet, "/Users/"+testUserId, "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testUserId, body["id"])
	assert.Equal(t, testUserName, body["userName"])
	assert.Equal(t, "John Doe", body["displayName"])
	assert.Equal(t, "ext-1", body["externalId"])
}

func (suite *SCIMUserTestSuite) TestGetUserNotFound() {
	t := suite.T()

	defer gock.Off()
	suite.mockGetUser(http.StatusNotFound)

	response := suite.request(http.MethodGet, "/Users/"+testUserId, "")

	assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestGetAllUsers() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/users/").
		MatchParam("$top", "100").
		Reply(http.StatusOK).
		JSON(map[string]any{
			"value":           []any{map[string]any{"id": "user-1"}, map[string]any{"id": "user-2"}},
			"@odata.nextLink": msGraphHost + msGraphPrefix + "/users/?$skiptoken=page2",
		})
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/users/").
		MatchParam("$skiptoken", "page2").
		Reply(http.StatusOK).
		JSON(map[string]any{"value": []any{map[string]any{"id": "user-3"}}})

	response := suite.request(http.MethodGet, "/Users", "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.EqualValues(t, 3, suite.decode(response)["totalResults"])
}

func (suite *SCIMUserTestSuite) TestFilterUsers() {
	t := suite.T()

	defer gock.Off()
	suite.mockListUsers(`userPrincipalName eq 'jdoe@example.com'`, msGraphUser)

	response := suite.request(http.MethodGet, "/Users?filter="+url.QueryEscape(`userName eq "jdoe"`), "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.EqualValues(t, 1, suite.decode(response)["totalResults"])
}

func (suite *SCIMUserTestSuite) TestGetAllUsersUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Get(msGraphPrefix + "/users/").
		Reply(http.StatusForbidden)

	response := suite.request(http.MethodGet, "/Users", "")

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestReplaceUser() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/users/" + testUserId).
		MatchType("json").
		JSON(msGraphUserRequest).
		Reply(http.StatusNoContent)
	suite.mockGetUser(http.StatusOK)

	response := suite.request(http.MethodPut, "/Users/"+testUserId, createUserRequest)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testUserId, body["id"])
	assert.Equal(t, testUserName, body["userName"])
}

func (suite *SCIMUserTestSuite) TestReplaceUserUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/users/" + testUserId).
		Reply(http.StatusBadRequest)

	response := suite.request(http.MethodPut, "/Users/"+testUserId, createUserRequest)

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMUserTestSuite) TestPatchUserNotImplemented() {
	t := suite.T()

	defer gock.Off()

	response := suite.request(http.MethodPatch, "/Users/"+testUserId, `
		{
		  "schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"],
		  "Operations": [{"op": "replace", "path": "displayName", "value": "Jane Doe"}]
		}
	`)

	assert.Equal(t, http.StatusNotImplemented, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

// Deleting a user that still exists is not tested: DeleteUser waits up to 7 x 5 seconds
// for Microsoft Graph to rename the user (see TODO).
func (suite *SCIMUserTestSuite) TestDeleteUserAlreadyGone() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Delete(msGraphPrefix + "/directory/deletedItems/" + testUserId).
		Reply(http.StatusNotFound)
	suite.mockGetUser(http.StatusNotFound)

	response := suite.request(http.MethodDelete, "/Users/"+testUserId, "")

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func TestSCIMUserTestSuite(t *testing.T) {
	suite.Run(t, new(SCIMUserTestSuite))
}

func (suite *SCIMUserTestSuite) request(method string, path string, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, _ := http.NewRequest(method, path, reader)

	response := httptest.NewRecorder()
	suite.server.ServeHTTP(response, request)
	return response
}

func (suite *SCIMUserTestSuite) decode(response *httptest.ResponseRecorder) map[string]any {
	body := map[string]any{}
	require.NoError(suite.T(), json.Unmarshal(response.Body.Bytes(), &body), response.Body.String())
	return body
}

func (suite *SCIMUserTestSuite) mockToken() {
	gock.New("https://login.microsoftonline.com").
		Post("/" + testTenantId + "/oauth2/v2.0/token").
		Reply(http.StatusOK).
		JSON(map[string]any{"access_token": "test-token", "expires_in": 3600})
}

func (suite *SCIMUserTestSuite) mockGetUser(status int) {
	mock := gock.New(msGraphHost).
		Get(msGraphPrefix + "/users/" + testUserId).
		Reply(status)
	if status == http.StatusOK {
		mock.JSON(msGraphUser)
	}
}

func (suite *SCIMUserTestSuite) mockListUsers(filter string, users ...map[string]any) {
	if users == nil {
		users = []map[string]any{}
	}
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/users/").
		MatchParam("$filter", filter).
		Reply(http.StatusOK).
		JSON(map[string]any{"value": users})
}
