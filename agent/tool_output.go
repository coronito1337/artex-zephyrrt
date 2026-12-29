package agent

// DefaultMaxToolOutputChars is the maximum head of a tool result fed to the
// model. Larger output is stored in full under the run's tool-output directory
// and the result carries an absolute path, so the agent can read the rest with
// Read/Grep/sed instead of paying for it in every subsequent context window.
const DefaultMaxToolOutputChars = 20000
