package recorder

import "testing"

const rtspHelpOld = `  -listen_timeout    <int>        .D....... set maximum timeout (in seconds) to wait for incoming connections (-1 is infinite, imply flag listen) (from INT_MIN to INT_MAX) (default -1)
  -timeout           <int>        .D....... set maximum timeout (in seconds) to wait for incoming connections (-1 is infinite, imply flag listen) (deprecated, use listen_timeout) (from INT_MIN to INT_MAX) (default -1)
  -stimeout          <int>        .D....... set timeout (in microseconds) of socket TCP I/O operations (from INT_MIN to INT_MAX) (default 0)
`

const rtspHelpV71 = `  -listen_timeout    <int64>      .D....... set maximum timeout (in seconds) to wait for incoming connections (-1 is infinite, imply flag listen) (from INT64_MIN to INT64_MAX) (default -1)
  -timeout           <int64>      .D....... set timeout (in microseconds) of socket TCP I/O operations (from INT64_MIN to INT64_MAX) (default 0)
`

const rtspHelpNew = `  -listen_timeout    <int>        .D......... set maximum timeout (in seconds) to wait for incoming connections (-1 is infinite, imply flag listen) (from INT_MIN to INT_MAX) (default -1)
  -timeout           <int64>      .D......... set timeout (in microseconds) of socket I/O operations (from INT_MIN to I64_MAX) (default 0)
`

func TestPickRTSPTimeoutOption(t *testing.T) {
	cases := []struct {
		name string
		help string
		want string
	}{
		{"old-uses-stimeout", rtspHelpOld, "-stimeout"},
		{"7.1-uses-timeout", rtspHelpV71, "-timeout"},
		{"8.x-uses-timeout", rtspHelpNew, "-timeout"},
		{"unknown-omits-flag", "  -timeout <int> set listen timeout", ""},
	}
	for _, c := range cases {
		args := pickRTSPTimeoutOption(c.help)
		got := ""
		if len(args) > 0 {
			got = args[0]
		}
		if got != c.want {
			t.Fatalf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}
