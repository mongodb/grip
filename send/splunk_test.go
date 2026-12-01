package send

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/mongodb/grip/level"
	"github.com/mongodb/grip/message"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
)

type SplunkSuite struct {
	info   SplunkConnectionInfo
	sender splunkLogger
	suite.Suite
}

func TestSplunkSuite(t *testing.T) {
	suite.Run(t, new(SplunkSuite))
}

func (s *SplunkSuite) SetupTest() {
	s.sender = splunkLogger{
		info:   SplunkConnectionInfo{},
		client: &splunkClientMock{},
		Base:   NewBase("name"),
	}

	s.NoError(s.sender.client.Create(http.DefaultClient, s.info))
	s.NoError(s.sender.SetLevel(LevelInfo{level.Debug, level.Info}))
}

func (s *SplunkSuite) TestEnvironmentVariableReader() {
	serverVal := "serverURL"
	tokenVal := "token"

	defer os.Setenv(splunkServerURL, os.Getenv(splunkServerURL))
	defer os.Setenv(splunkClientToken, os.Getenv(splunkClientToken))

	s.NoError(os.Setenv(splunkServerURL, serverVal))
	s.NoError(os.Setenv(splunkClientToken, tokenVal))

	info := GetSplunkConnectionInfo()

	s.Equal(serverVal, info.ServerURL)
	s.Equal(tokenVal, info.Token)
}

func (s *SplunkSuite) TestNewConstructor() {
	sender, err := NewSplunkLogger("name", s.info, LevelInfo{level.Debug, level.Info})
	s.NoError(err)
	s.NotNil(sender)
}

func (s *SplunkSuite) TestAutoConstructor() {
	serverVal := "serverURL"
	tokenVal := "token"

	defer os.Setenv(splunkServerURL, os.Getenv(splunkServerURL))
	defer os.Setenv(splunkClientToken, os.Getenv(splunkClientToken))

	s.NoError(os.Setenv(splunkServerURL, serverVal))
	s.NoError(os.Setenv(splunkClientToken, tokenVal))

	sender, err := MakeSplunkLogger("name")
	s.NoError(err)
	s.NotNil(sender)
}

func (s *SplunkSuite) TestAutoConstructorFailsWhenEnvVarFails() {
	serverVal := ""
	tokenVal := ""

	defer os.Setenv(splunkServerURL, os.Getenv(splunkServerURL))
	defer os.Setenv(splunkClientToken, os.Getenv(splunkClientToken))

	s.NoError(os.Setenv(splunkServerURL, serverVal))
	s.NoError(os.Setenv(splunkClientToken, tokenVal))

	sender, err := MakeSplunkLogger("name")
	s.Error(err)
	s.Nil(sender)

	serverVal = "serverVal"

	s.NoError(os.Setenv(splunkServerURL, serverVal))
	sender, err = MakeSplunkLogger("name")
	s.Error(err)
	s.Nil(sender)
}

func (s *SplunkSuite) TestSendMethod() {
	mock, ok := s.sender.client.(*splunkClientMock)
	s.True(ok)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)

	m := message.NewDefaultMessage(level.Debug, "hello")
	s.sender.Send(s.T().Context(), m)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)

	m = message.NewDefaultMessage(level.Alert, "")
	s.sender.Send(s.T().Context(), m)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)

	m = message.NewDefaultMessage(level.Alert, "world")
	s.sender.Send(s.T().Context(), m)
	s.Equal(mock.numSent, 1)
	s.Equal(mock.httpSent, 1)
}

func (s *SplunkSuite) TestSendMethodWithError() {
	mock, ok := s.sender.client.(*splunkClientMock)
	s.True(ok)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)
	s.False(mock.failSend)

	m := message.NewDefaultMessage(level.Alert, "world")
	s.sender.Send(s.T().Context(), m)
	s.Equal(mock.numSent, 1)
	s.Equal(mock.httpSent, 1)

	mock.failSend = true
	s.sender.Send(s.T().Context(), m)
	s.Equal(mock.numSent, 1)
	s.Equal(mock.httpSent, 1)
}

func (s *SplunkSuite) TestBatchSendMethod() {
	mock, ok := s.sender.client.(*splunkClientMock)
	s.True(ok)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)

	m1 := message.NewDefaultMessage(level.Alert, "hello")
	m2 := message.NewDefaultMessage(level.Debug, "hello")
	m3 := message.NewDefaultMessage(level.Alert, "")
	m4 := message.NewDefaultMessage(level.Alert, "hello")

	g := message.MakeGroupComposer(m1, m2, m3, m4)

	s.sender.Send(s.T().Context(), g)
	s.Equal(mock.numSent, 2)
	s.Equal(mock.httpSent, 1)
}

func (s *SplunkSuite) TestBatchSendMethodWithEror() {
	mock, ok := s.sender.client.(*splunkClientMock)
	s.True(ok)
	s.Equal(mock.numSent, 0)
	s.Equal(mock.httpSent, 0)
	s.False(mock.failSend)

	m1 := message.NewDefaultMessage(level.Alert, "hello")
	m2 := message.NewDefaultMessage(level.Debug, "hello")
	m3 := message.NewDefaultMessage(level.Alert, "")
	m4 := message.NewDefaultMessage(level.Alert, "hello")

	g := message.MakeGroupComposer(m1, m2, m3, m4)

	s.sender.Send(s.T().Context(), g)
	s.Equal(mock.numSent, 2)
	s.Equal(mock.httpSent, 1)

	mock.failSend = true
	s.sender.Send(s.T().Context(), g)
	s.Equal(mock.numSent, 2)
	s.Equal(mock.httpSent, 1)
}

type recordingRoundTripper struct {
	requests int
}

func (rt *recordingRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.requests++
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(`{"text":"Success","code":0}`)),
		Request:    req,
	}, nil
}

func TestNewSplunkLoggerWithClientSendsThroughGivenClient(t *testing.T) {
	rt := &recordingRoundTripper{}
	info := SplunkConnectionInfo{ServerURL: "http://splunk.example.com", Token: "token"}
	sender, err := NewSplunkLoggerWithClient("name", info, LevelInfo{level.Debug, level.Info}, &http.Client{Transport: rt})
	require.NoError(t, err)

	sender.Send(t.Context(), message.NewDefaultMessage(level.Alert, "hello"))
	assert.Equal(t, 1, rt.requests)
}
