# centaur-operator
Centaur Kubernetes Operator

## Development

Requires Go, Docker and [Task](https://taskfile.dev). Tools are installed into `./bin` on first use.

```sh
task --list     # all tasks
task build      # regenerate manifests and build bin/manager
task test       # unit and envtest tests
task lint       # golangci-lint
task test-e2e   # e2e tests on a throwaway Kind cluster
```
