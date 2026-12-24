# Browser scenarios

These tests play the scenarios of [spec/scenarios](../spec/scenarios) in Chromium. Each scenario runs twice, at the width of a computer and at the width of a phone.

Every worker starts a world of its own: the program built from this tree, a bare git repository as its store, HTTPS in front of it, a sign-in provider with five fictional people, and a site of another origin that embeds a form under a strict Content-Security-Policy. Only the outside services are fakes, the ones `--dev-fake-connectors` puts in.

## Run them

```sh
make build
cd e2e
npm ci
npx playwright install --only-shell chromium
npx playwright test
```

`AEMARKET_BINARY` names another binary, and `E2E_WORKERS` sets how many worlds run side by side.

## Add or change a scenario

A file in `spec/scenarios` holds the text in English and Russian, in words that a person who does not read code can judge. A test plays that text line by line through `given`, `when` and `then`. The run fails when a line of the text has no step, and it does not start when a file has no test.

## The lists of controls

`tests/controls.spec.ts` writes down every button, link, field and tab of 28 screens and compares them with the lists in `tests/controls`. A control that disappears fails the run. When a change is meant to add or remove a control, renew the lists and commit them, so that the reviewer sees the change in the diff:

```sh
npx playwright test controls --update-snapshots
```

## The site check

`serve-demo.sh` serves the program with the data of `demo/` for the site check of agent-proof, which `agent-proof-web.yaml` configures.
