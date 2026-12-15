# Linkspan

Makes Airavata the control plane a job's [Linkspan](https://github.com/cyber-shuttle/linkspan)
links back to, and launches notebook sessions over it. The user guide is
[docs/notebooks.md](../../docs/notebooks.md).

- `linkspan` holds the link (`registry.go`, `api.go`), the secrets issued per submission
  (`jupyter.go`, `ProcessLink`), and the seeded **Jupyter Notebook** template (`seed.go`).
  `internal/db` migrates and seeds it, so it must not import the process services.
- `linkspan/notebook` launches sessions: `POST /api/v1/notebooks` registers a data product
  on the caller's Airavata storage, creates a process of a notebook deployment with its
  `link_config` FILE input pointing at that product, issues the process a
  `JupyterLinkConfig`, writes its `EnvFile()` into the product, and launches. Input
  staging copies it to `<work dir>/link_config`, which the deployment's run section
  sources.

## Running Linkspan by hand

With the exports of a `link_config` in the environment:

```
./linkspan --port "$CS_CONTROL_PORT" --workflow workflow.yaml --tunnel-enable --tunnel-mode=link --tunnel-link-args="--url $CS_LINK_URL"
```
