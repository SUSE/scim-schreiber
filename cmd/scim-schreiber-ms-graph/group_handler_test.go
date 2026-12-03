package main

import (
	"encoding/json"
	"fmt"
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
	testTenantId  = "test-tenant"
	testGroupId   = "test-group"
	testUserId    = "f52201e8-1faa-4374-8ccf-9856e8c65eb1"
	msGraphHost   = "https://graph.microsoft.com"
	msGraphPrefix = "/v1.0"
)

type SCIMGroupTestSuite struct {
	suite.Suite
	server http.Handler
}

func (suite *SCIMGroupTestSuite) SetupSuite() {
	t := suite.T()

	client, err := createMsGraphClient(func(cfg *msgraph.Config) {
		cfg.TenantId = testTenantId
	})
	require.NoError(t, err)

	defer gock.Off()
	suite.mockToken()
	require.NoError(t, client.NegotiateAccessToken())

	s, err := createSCIMServer(Config{}, client)
	require.NoError(t, err)

	suite.server = s
}

func (suite *SCIMGroupTestSuite) TestCreateGroup() {
	t := suite.T()

	defer gock.Off()
	suite.mockListGroups(`mailNickname eq 'team-a'`)
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/groups/").
		MatchType("json").
		JSON(map[string]any{"displayName": "Team A", "mailEnabled": false, "mailNickname": "team-a", "securityEnabled": true}).
		Reply(http.StatusCreated).
		JSON(map[string]any{"id": testGroupId, "createdDateTime": "2026-12-02T10:00:00Z"})

	response := suite.request(http.MethodPost, "/Groups", groupRequest("Team A"))

	assert.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testGroupId, body["id"])
	assert.Equal(t, "Team A", body["displayName"])
}

func (suite *SCIMGroupTestSuite) TestCreateGroupAlreadyExists() {
	t := suite.T()

	defer gock.Off()
	suite.mockListGroups(`mailNickname eq 'team-a'`, map[string]any{"id": testGroupId, "displayName": "Team A"})

	response := suite.request(http.MethodPost, "/Groups", groupRequest("Team A"))

	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestCreateGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	suite.mockListGroups(`mailNickname eq 'team-a'`)
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/groups/").
		Reply(http.StatusBadRequest)

	response := suite.request(http.MethodPost, "/Groups", groupRequest("Team A"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestGetGroup() {
	t := suite.T()

	defer gock.Off()
	suite.mockGetGroup("Team A")
	suite.mockGroupMembers(testUserId)

	response := suite.request(http.MethodGet, "/Groups/"+testGroupId, "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testGroupId, body["id"])
	assert.Equal(t, "Team A", body["displayName"])
	assert.Equal(t, []any{
		map[string]any{"value": testUserId, "display": "Jane Doe (jane@example.com)"},
	}, body["members"])
}

func (suite *SCIMGroupTestSuite) TestGetGroupNotFound() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Get(msGraphPrefix + "/groups/" + testGroupId).
		Reply(http.StatusNotFound)

	response := suite.request(http.MethodGet, "/Groups/"+testGroupId, "")

	assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestGetAllGroups() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/groups/").
		MatchParam("$top", "100").
		Reply(http.StatusOK).
		JSON(map[string]any{
			"value":           []any{map[string]any{"id": "group-1"}, map[string]any{"id": "group-2"}},
			"@odata.nextLink": msGraphHost + msGraphPrefix + "/groups/?$skiptoken=page2",
		})
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/groups/").
		MatchParam("$skiptoken", "page2").
		Reply(http.StatusOK).
		JSON(map[string]any{"value": []any{map[string]any{"id": "group-3"}}})

	response := suite.request(http.MethodGet, "/Groups", "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.EqualValues(t, 3, suite.decode(response)["totalResults"])
}

func (suite *SCIMGroupTestSuite) TestFilterGroups() {
	t := suite.T()

	defer gock.Off()
	suite.mockListGroups(`displayName eq 'Team A'`, map[string]any{"id": testGroupId, "displayName": "Team A"})

	response := suite.request(http.MethodGet, "/Groups?filter="+url.QueryEscape(`displayName eq "Team A"`), "")

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.EqualValues(t, 1, suite.decode(response)["totalResults"])
}

func (suite *SCIMGroupTestSuite) TestGetAllGroupsUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Get(msGraphPrefix + "/groups/").
		Reply(http.StatusForbidden)

	response := suite.request(http.MethodGet, "/Groups", "")

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestReplaceGroup() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/groups/" + testGroupId).
		MatchType("json").
		JSON(map[string]any{"displayName": "Team B", "mailEnabled": false, "mailNickname": "team-b", "securityEnabled": true}).
		Reply(http.StatusNoContent)
	suite.mockGetGroup("Team B")
	suite.mockGroupMembers()

	response := suite.request(http.MethodPut, "/Groups/"+testGroupId, groupRequest("Team B"))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	body := suite.decode(response)
	assert.Equal(t, testGroupId, body["id"])
	assert.Equal(t, "Team B", body["displayName"])
}

func (suite *SCIMGroupTestSuite) TestReplaceGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/groups/" + testGroupId).
		Reply(http.StatusBadRequest)

	response := suite.request(http.MethodPut, "/Groups/"+testGroupId, groupRequest("Team B"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestDeleteGroup() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Delete(msGraphPrefix + "/groups/" + testGroupId).
		Reply(http.StatusNoContent)

	response := suite.request(http.MethodDelete, "/Groups/"+testGroupId, "")

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestDeleteGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.New(msGraphHost).
		Delete(msGraphPrefix + "/groups/" + testGroupId).
		Reply(http.StatusForbidden)

	response := suite.request(http.MethodDelete, "/Groups/"+testGroupId, "")

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchAddMember() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers()
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/groups/" + testGroupId + "/members/$ref").
		Reply(http.StatusNoContent)

	response := suite.patch(fmt.Sprintf(`{"op": "add", "path": "members", "value": [{"value": "%s"}]}`, testUserId))

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchAddMemberAlreadyInGroup() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers(testUserId)

	response := suite.patch(fmt.Sprintf(`{"op": "add", "path": "members", "value": [{"value": "%s"}]}`, testUserId))

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchRemoveMemberWithValueList() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers(testUserId)
	suite.mockRemoveMember(http.StatusNoContent)

	response := suite.patch(fmt.Sprintf(`{"op": "remove", "path": "members", "value": [{"value": "%s"}]}`, testUserId))

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchRemoveMemberWithFilter() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers(testUserId)
	suite.mockRemoveMember(http.StatusNoContent)

	response := suite.patch(fmt.Sprintf(`{"op": "remove", "path": "members[value eq \"%s\"]"}`, testUserId))

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchRemoveMemberNotInGroup() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers()

	response := suite.patch(fmt.Sprintf(`{"op": "remove", "path": "members[value eq \"%s\"]"}`, testUserId))

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchRemoveMemberUpstreamError() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers(testUserId)
	suite.mockRemoveMember(http.StatusForbidden)

	response := suite.patch(fmt.Sprintf(`{"op": "remove", "path": "members[value eq \"%s\"]"}`, testUserId))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchRemoveMemberUnsupportedFilterIsIgnored() {
	t := suite.T()

	defer gock.Off()
	suite.mockGroupMembers(testUserId)

	response := suite.patch(`{"op": "remove", "path": "members[value co \"f522\"]"}`)

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatchReplaceDisplayNameNotAllowed() {
	t := suite.T()

	defer gock.Off()

	response := suite.patch(`{"op": "replace", "path": "displayName", "value": "New name"}`)

	assert.Equal(t, http.StatusNotImplemented, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func TestSCIMGroupTestSuite(t *testing.T) {
	suite.Run(t, new(SCIMGroupTestSuite))
}

func groupRequest(displayName string) string {
	return fmt.Sprintf(`
		{
		  "schemas": ["urn:ietf:params:scim:schemas:core:2.0:Group"],
		  "externalId": "authentik-group-id",
		  "displayName": "%s"
		}
	`, displayName)
}

func (suite *SCIMGroupTestSuite) request(method string, path string, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, _ := http.NewRequest(method, path, reader)

	response := httptest.NewRecorder()
	suite.server.ServeHTTP(response, request)
	return response
}

func (suite *SCIMGroupTestSuite) patch(operations string) *httptest.ResponseRecorder {
	return suite.request(http.MethodPatch, "/Groups/"+testGroupId, fmt.Sprintf(`
		{
		  "schemas": ["urn:ietf:params:scim:api:messages:2.0:PatchOp"],
		  "Operations": [%s]
		}
	`, operations))
}

func (suite *SCIMGroupTestSuite) decode(response *httptest.ResponseRecorder) map[string]any {
	body := map[string]any{}
	require.NoError(suite.T(), json.Unmarshal(response.Body.Bytes(), &body), response.Body.String())
	return body
}

func (suite *SCIMGroupTestSuite) mockToken() {
	gock.New("https://login.microsoftonline.com").
		Post("/" + testTenantId + "/oauth2/v2.0/token").
		Reply(http.StatusOK).
		JSON(map[string]any{"access_token": "test-token", "expires_in": 3600})
}

func (suite *SCIMGroupTestSuite) mockGetGroup(displayName string) {
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/groups/"+testGroupId).
		MatchParam("$select", "id,displayName,createdDateTime").
		Reply(http.StatusOK).
		JSON(map[string]any{"id": testGroupId, "displayName": displayName, "createdDateTime": "2026-12-02T10:00:00Z"})
}

func (suite *SCIMGroupTestSuite) mockGroupMembers(memberIds ...string) {
	members := []map[string]string{}
	for _, id := range memberIds {
		members = append(members, map[string]string{"id": id, "displayName": "Jane Doe", "userPrincipalName": "jane@example.com"})
	}

	gock.New(msGraphHost).
		Get(msGraphPrefix + "/groups/" + testGroupId + "/members").
		Reply(http.StatusOK).
		JSON(map[string]any{"value": members})
}

func (suite *SCIMGroupTestSuite) mockListGroups(filter string, groups ...map[string]any) {
	if groups == nil {
		groups = []map[string]any{}
	}
	gock.New(msGraphHost).
		Get(msGraphPrefix+"/groups/").
		MatchParam("$filter", filter).
		Reply(http.StatusOK).
		JSON(map[string]any{"value": groups})
}

func (suite *SCIMGroupTestSuite) mockRemoveMember(status int) {
	gock.New(msGraphHost).
		Delete(msGraphPrefix + "/groups/" + testGroupId + "/members/" + testUserId + "/$ref").
		Reply(status)
}
