# The browser worker of the Content section

Some destinations of aemarket's publisher have no API that the service may use: LinkedIn articles and newsletters, Medium (new integrations are closed, so the worker uses Medium's import tool), Habr (its API is closed) and OpenNet (a web form). For them aemarket queues a browser job, and the worker `aemarket-browser` runs it in a Chromium that keeps a persistent profile per account. The worker posts a screenshot of every step, so the owner can see in the post what the browser did and where it stopped.

The browser runs in a window on an Xvfb display. noVNC shows that window, and aemarket proxies noVNC at `/content/browser-view/` behind its own sign-in, for admins only. The owner uses this view twice. First, he logs in once per account: the Channels tab queues a login job, the worker opens the login page, and the job finishes when the page shows that the account is signed in. Second, he finishes the posts the worker stops before publishing. Habr stops at the publication settings, where the owner chooses hubs and tags and presses "Publish" himself. OpenNet stops before sending, where the owner enters the code from the picture and sends the form. A Medium import without "publish" stops in the publish dialog with the tags filled in.

## What is here

| File | What it is |
|---|---|
| `Dockerfile` | the image: Chromium, Xvfb, x11vnc, noVNC and `aemarket-browser`; build it from the repository root with `docker build -f deploy/content-browser/Dockerfile .` |
| `entrypoint.sh` | starts the display, the VNC server (localhost only), noVNC on port 6080 and the worker |
| `deployment.yaml` | one replica with the `Recreate` strategy, because two browsers must not open the same profiles |
| `pvc.yaml` | the volume `aemarket-browser` with the profiles, 10 GiB |
| `service.yaml` | noVNC on port 6080, inside the cluster only |
| `rbac.yaml` | the service account `aemarket` and its right to read and write the Secret `aemarket-content`, where aemarket keeps the accounts' tokens |
| `kustomization.yaml` | all of the above in the namespace `aemarket-demo` |

Render the manifests with `kubectl kustomize deploy/content-browser`. Change the namespace in `kustomization.yaml` for another stand.

## Settings

The worker reads:

| Variable | Meaning |
|---|---|
| `AEMARKET_URL` | aemarket's address inside the cluster, `http://aemarket:8790` |
| `AEMARKET_BROWSER_TOKEN` | the worker's token, from the Secret `aemarket-browser`, key `token` |
| `AEMARKET_BROWSER_PROFILES` | where the profiles live, `/profiles` |
| `AEMARKET_BROWSER_NO_SANDBOX` | `1` in the pod: Chromium's own sandbox needs user namespaces, which the restricted pod does not have |
| `DISPLAY` | the Xvfb display, `:99` |

aemarket needs:

| Variable | Meaning |
|---|---|
| `AEMARKET_BROWSER_TOKEN` | the same token as the worker's; without it the worker routes do not exist |
| `AEMARKET_BROWSER_VIEW_URL` | `http://aemarket-browser:6080/`, the noVNC address that aemarket proxies to admins |

The aemarket pod must run as the service account `aemarket` (`serviceAccountName: aemarket`) to write the Secret `aemarket-content`. Create the worker's token once:

```sh
kubectl --context <context> -n aemarket-demo create secret generic aemarket-browser --from-literal=token="$(openssl rand -hex 32)"
```

Give aemarket the same value as `AEMARKET_BROWSER_TOKEN`.

## How a job runs

1. The worker claims the oldest queued job with `POST /hooks/content-browser/claim`. A job that a worker held for more than ten minutes goes back to the queue.
2. It downloads the job's images with `GET /hooks/content-browser/media/<sha>`. It can download only the files of the jobs it holds.
3. It runs the job's script in a new tab of the account's browser and posts a PNG after every step with `POST /hooks/content-browser/<id>/screenshot?step=<name>`.
4. It reports the end with `POST /hooks/content-browser/<id>/finish`. When a step fails, the job fails with the step's name and the post shows the error and the screenshot of that step. Tabs of failed and handed-off jobs stay open in the browser view.

The selectors of every script are kept in one table at the top of its file (`cmd/aemarket-browser/habr.go`, `medium.go`, `linkedin.go`, `opennet.go`, `login.go`). When a site changes its editor, the failed step and its screenshot show which entry to fix.
