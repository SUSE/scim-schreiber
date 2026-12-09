package main

import (
	"fmt"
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
	testTenantId  = "test-tenant"
	testGroupId   = "test-group"
	testUserId    = "f52201e8-1faa-4374-8ccf-9856e8c65eb1"
	msGraphHost   = "https://graph.microsoft.com"
	msGraphPrefix = "/v1.0"
)

//go:embed testdata/expectations/groups/replace-group.json
var replaceGroupResponse string

//go:embed testdata/expectations/groups/get-group.json
var getGroupResponse string

//go:embed testdata/expectations/groups/filter-response.json
var groupFilterResponse string

//go:embed testdata/expectations/groups/group-list.json
var groupListResponse string

//go:embed testdata/expectations/groups/create-group.json
var createGroupResponse string

type SCIMGroupTestSuite struct {
	suite.Suite
	server http.Handler
}

func (suite *SCIMGroupTestSuite) SetupSuite() {
	t := suite.T()

	client, err := createMsGraphClient(func(cfg *msgraph.Config) { // Empty cfg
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
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/", "no-groups.json").MatchParam("$filter", "mailNickname eq 'team-a'")
	gock.New(msGraphHost).
		Post(msGraphPrefix + "/groups/").
		MatchType("json").
		File(filepath.Join(".", "testdata", "expectations", "groups", "create-group-request.json")).
		Reply(http.StatusCreated).
		File(suite.stub("create-group-response.json"))

	response := suite.request(t, http.MethodPost, "/Groups", suite.requestFile(t, "create-group.json"))

	assert.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, createGroupResponse, response.Body.String())
}

func (suite *SCIMGroupTestSuite) TestCreateGroupAlreadyExists() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/", "filter.json").MatchParam("$filter", "mailNickname eq 'team-a'")

	response := suite.request(t, http.MethodPost, "/Groups", suite.requestFile(t, "create-group.json"))

	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestCreateGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/", "no-groups.json").MatchParam("$filter", "mailNickname eq 'team-a'")
	gock.New(msGraphHost).Post(msGraphPrefix + "/groups/").Reply(http.StatusBadRequest)

	response := suite.request(t, http.MethodPost, "/Groups", suite.requestFile(t, "create-group.json"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestGetGroup() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId, "get-group.json")
	suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")

	response := suite.request(t, http.MethodGet, "/Groups/"+testGroupId, nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, getGroupResponse, response.Body.String())
}

func (suite *SCIMGroupTestSuite) TestGetGroupNotFound() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Get(msGraphPrefix + "/groups/" + testGroupId).Reply(http.StatusNotFound)

	response := suite.request(t, http.MethodGet, "/Groups/"+testGroupId, nil)

	assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestList() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/", "list-groups-page-1.json").MatchParam("$top", "100")
	suite.mockOk(t, msGraphPrefix+"/groups/", "list-groups-page-2.json").MatchParam("$skiptoken", "page2")

	response := suite.request(t, http.MethodGet, "/Groups", nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, groupListResponse, response.Body.String())
}

func (suite *SCIMGroupTestSuite) TestFilter() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	suite.mockOk(t, msGraphPrefix+"/groups/", "filter.json").MatchParam("$filter", "displayName eq 'Team A'")

	response := suite.request(t, http.MethodGet, "/Groups?filter="+url.QueryEscape(`displayName eq "Team A"`), nil)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, groupFilterResponse, response.Body.String())
}

func (suite *SCIMGroupTestSuite) TestListUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Get(msGraphPrefix + "/groups/").Reply(http.StatusForbidden)

	response := suite.request(t, http.MethodGet, "/Groups", nil)

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestReplaceGroup() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).
		Patch(msGraphPrefix + "/groups/" + testGroupId).
		MatchType("json").
		File(filepath.Join(".", "testdata", "expectations", "groups", "replace-group-request.json")).
		Reply(http.StatusNoContent)
	suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId, "replaced-group.json")
	suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "no-members.json")

	response := suite.request(t, http.MethodPut, "/Groups/"+testGroupId, suite.requestFile(t, "replace-group.json"))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
	assert.JSONEq(t, replaceGroupResponse, response.Body.String())
}

func (suite *SCIMGroupTestSuite) TestReplaceGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Patch(msGraphPrefix + "/groups/" + testGroupId).Reply(http.StatusBadRequest)

	response := suite.request(t, http.MethodPut, "/Groups/"+testGroupId, suite.requestFile(t, "replace-group.json"))

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestDeleteGroup() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Delete(msGraphPrefix + "/groups/" + testGroupId).Reply(http.StatusNoContent)

	response := suite.request(t, http.MethodDelete, "/Groups/"+testGroupId, nil)

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestDeleteGroupUpstreamError() {
	t := suite.T()

	defer gock.Off()
	gock.Observe(gock.DumpRequest)
	gock.New(msGraphHost).Delete(msGraphPrefix + "/groups/" + testGroupId).Reply(http.StatusForbidden)

	response := suite.request(t, http.MethodDelete, "/Groups/"+testGroupId, nil)

	assert.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
}

func (suite *SCIMGroupTestSuite) TestPatch() {
	t := suite.T()

	removeMember := func(status int) {
		gock.New(msGraphHost).
			Delete(msGraphPrefix + "/groups/" + testGroupId + "/members/" + testUserId + "/$ref").
			Reply(status)
	}

	tests := map[string]struct {
		request   string
		status    int
		mockSetup func()
	}{
		"addMemberPathStyle": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "add", "path": "members", "value": [{"value": "%s"}]
                 }
               ]
             }
          `, testUserId),
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "no-members.json")
				gock.New(msGraphHost).
					Post(msGraphPrefix + "/groups/" + testGroupId + "/members/$ref").
					Reply(http.StatusNoContent)
			},
		},
		"addMemberAlreadyInGroup": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "add", "path": "members", "value": [{"value": "%s"}]
                 }
               ]
             }
          `, testUserId),
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")
			},
		},
		"removeMemberPathStyle": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "remove", "path": "members", "value": [{"value": "%s"}]
                 }
               ]
             }
          `, testUserId),
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")
				removeMember(http.StatusNoContent)
			},
		},
		"removeMemberWithFilterAST": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "remove", "path": "members[value eq \"%s\"]"
                 }
               ]
             }
          `, testUserId),
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")
				removeMember(http.StatusNoContent)
			},
		},
		"removeMemberNotInGroup": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "remove", "path": "members[value eq \"%s\"]"
                 }
               ]
             }
          `, testUserId),
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "no-members.json")
			},
		},
		"removeMemberUpstreamError": {
			request: fmt.Sprintf(`
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "remove", "path": "members[value eq \"%s\"]"
                 }
               ]
             }
          `, testUserId),
			status: http.StatusInternalServerError,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")
				removeMember(http.StatusForbidden)
			},
		},
		"removeMemberUnsupportedFilterIsIgnored": {
			request: `
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "remove", "path": "members[value co \"f522\"]"
                 }
               ]
             }
          `,
			status: http.StatusNoContent,
			mockSetup: func() {
				suite.mockOk(t, msGraphPrefix+"/groups/"+testGroupId+"/members", "members.json")
			},
		},
		"replaceDisplayNameNotAllowed": {
			request: `
             {
               "schemas": [
                "urn:ietf:params:scim:api:messages:2.0:PatchOp"
               ],
               "Operations": [
                 {
                   "op": "replace", "path": "displayName", "value": "New name"
                 }
               ]
             }
          `,
			status:    http.StatusNotImplemented,
			mockSetup: func() {},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			defer gock.Off()
			gock.Observe(gock.DumpRequest)

			test.mockSetup()

			request, _ := http.NewRequest(http.MethodPatch, "/Groups/"+testGroupId, strings.NewReader(test.request))

			response := httptest.NewRecorder()
			suite.server.ServeHTTP(response, request)

			assert.Equal(t, test.status, response.Code, response.Body.String())
			assert.True(t, gock.IsDone(), "expected all mocked calls to be consumed")
		})
	}
}

func TestSCIMGroupTestSuite(t *testing.T) {
	suite.Run(t, new(SCIMGroupTestSuite))
}

func (suite *SCIMGroupTestSuite) request(t *testing.T, method string, path string, body *os.File) *httptest.ResponseRecorder {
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

func (suite *SCIMGroupTestSuite) requestFile(t *testing.T, name string) *os.File {
	file, err := os.Open(filepath.Join(".", "testdata", "requests", "groups", name))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, file.Close())
	})
	return file
}

func (suite *SCIMGroupTestSuite) stub(name string) string {
	return filepath.Join(".", "testdata", "stubs", "groups", name)
}

func (suite *SCIMGroupTestSuite) mockOk(t *testing.T, path string, responseFile string) *gock.Request {
	request := gock.New(msGraphHost).Get(path)
	request.Reply(http.StatusOK).File(suite.stub(responseFile))
	return request
}

func (suite *SCIMGroupTestSuite) mockToken() {
	gock.New("https://login.microsoftonline.com").
		Post("/" + testTenantId + "/oauth2/v2.0/token").
		Reply(http.StatusOK).
		File(suite.stub("token.json"))
}
