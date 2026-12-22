# Headless forms: a site renders the form, aemarket takes the answers

The embed script (`/f/{slug}.js`) and the form's own page (`/f/{slug}`) draw
the form for the site. Some sites want to draw it themselves: in their own
components, with their own markup and validation messages next to the
fields, inside a static site generator's templates. For them the form engine
is a backend only. The site asks for the form's description and a fresh
token, renders the fields, and posts the answers to the same endpoint the
script uses. Everything on the server stays as it is: the guard, the
captcha, the rate limits, the CRM records, the notifications and the
confirmation mails.

The design of forms is in [docs/design/crm.md](design/crm.md), sections
"Forms and submissions" and "Forms: embedding".

## The flow

1. The form is created in aemarket as usual, and the site's origin
   (`https://aenix.io`, no path) is added to its `allowed_origins`.
2. When a visitor opens the page, the site's script fetches
   `GET /f/{slug}.json`. The answer describes the form and carries a signed
   token issued at that moment.
3. The site renders the fields from the description (or from its own
   markup, keyed by the same field keys) and keeps the token, the empty
   honeypot field and, when Turnstile is on, the Cloudflare widget.
4. On submit the site posts JSON to the `endpoint` from the description and
   shows what comes back: the thank-you text, a redirect, the download
   links, the private edit link of a call for papers, or the errors next to
   the fields.

The token must be fetched in the visitor's browser for each visit, not at
build time: it counts the minimum fill time from the moment it was issued,
expires after 24 hours and sends at most three submissions, so one token
baked into a static page would stop working after three visitors.

## `GET /f/{slug}.json`

The answer is never cached (`Cache-Control: no-store`). A request with an
`Origin` header from a site outside the form's `allowed_origins` gets 403
and no token. A request without `Origin` (a server-side client) gets the
description without CORS headers.

```http
GET /f/demo-request.json HTTP/1.1
Host: aemarket.aenix.io
Origin: https://aenix.io
```

```http
HTTP/1.1 200 OK
Content-Type: application/json; charset=utf-8
Cache-Control: no-store
Access-Control-Allow-Origin: https://aenix.io
Vary: Origin
```

```json
{
  "ok": true,
  "slug": "demo-request",
  "title": "Book a demo",
  "description": "We will show you Cozystack on your hardware.",
  "language": "en",
  "fields": [
    {"key": "name", "type": "text", "label": "Your name", "required": true, "input_type": "text", "autocomplete": "name"},
    {"key": "email", "type": "email", "label": "Work email", "required": true, "help": "We reply here.", "input_type": "email", "autocomplete": "email"},
    {"key": "size", "type": "select", "label": "Cluster size", "required": false,
     "options": [{"value": "s", "label": "Small"}, {"value": "l", "label": "Large"}]},
    {"key": "topics", "type": "multiselect", "label": "Topics", "required": false,
     "options": [{"value": "vm", "label": "VMs"}, {"value": "db", "label": "Databases"}]},
    {"key": "message", "type": "textarea", "label": "Message", "required": false, "placeholder": "Tell us more"},
    {"key": "consent", "type": "consent", "label": "I agree to the privacy policy", "required": true},
    {"key": "lang", "type": "hidden", "required": false, "default": "en", "input_type": "hidden"}
  ],
  "submit_label": "Send",
  "thank_you": "Thanks, talk soon!",
  "privacy_url": "https://aenix.io/privacy",
  "endpoint": "https://aemarket.aenix.io/f/demo-request",
  "editable": false,
  "closed": false,
  "token": "ZGVtby1yZXF1ZXN0fDE3OTc1MDE2MDAwMDA.k3X…",
  "token_field": "_token",
  "honeypot_field": "_website",
  "turnstile": {"required": true, "site_key": "0x4AAAAAAA…", "response_field": "cf-turnstile-response"},
  "words": {"optional": "optional", "sending": "Sending…", "failed": "Something went wrong. Please try again in a minute.",
            "speaker": "Co-speaker %d", "name": "Name", "email": "Email", "bio": "Bio",
            "privacy": "Privacy policy", "download": "Your download", "honeypot": "Leave this field empty"}
}
```

| Key | Meaning |
| --- | --- |
| `fields[].type` | the field type: `text`, `textarea`, `number`, `money`, `percent`, `date`, `select`, `multiselect`, `checkbox`, `url`, `email`, `phone`, `company`, `person`, `consent`, `hidden`, `speakers` |
| `fields[].input_type`, `input_mode`, `autocomplete` | the HTML attributes our own page uses for a field drawn as `<input>`; absent for selects, text areas, checkboxes and speakers |
| `fields[].default` | the value of a hidden field: send it back as is |
| `fields[].max_items` | how many co-speakers a `speakers` field takes |
| `redirect_url` | where the visitor goes after a submission, when the form sends them to a page of the site instead of a thank-you text |
| `deadline`, `deadline_text` | the form's deadline (RFC 3339 and as the form's page writes it, in AoE); absent without one |
| `editable` | every submission gets a private link to change the answers until the deadline (a call for papers) |
| `closed`, `closed_message` | the deadline has passed: show the message instead of the form. A closed form has no `token` |
| `download.title` | a lead-magnet form names its resource here; the file links come only in the answer to a submission |
| `turnstile` | `required` is true when the server checks Cloudflare Turnstile; render the widget with `site_key` and send its response as `response_field` |
| `words` | the form's interface texts in its language, for a site that wants the wording of our own page |

The description holds only what the form's own page shows. Who is
notified, the reviewers of a call for papers, where the answers go in the
CRM (`maps_to`, the target), the decision and confirmation mails, the
download links and `allowed_origins` stay on the server.

An inactive or unknown form answers 404 with an RFC 7807 problem, readable
from any site because it tells nothing a GET of the form's page would not:

```json
{"type": "about:blank", "title": "Not Found", "status": 404, "detail": "This form is not available.", "code": "formNotFound"}
```

## `POST /f/{slug}`

The site posts the answers by field key together with the service fields.
With `Content-Type: application/json` the browser first sends a CORS
preflight (`OPTIONS /f/{slug}`), which the server answers for the form's
allowed origins; the answer is JSON in every case.

```http
POST /f/demo-request HTTP/1.1
Host: aemarket.aenix.io
Origin: https://aenix.io
Content-Type: application/json
Accept: application/json
```

```json
{
  "name": "Anna Berg",
  "email": "anna@acme.com",
  "size": "l",
  "topics": ["vm", "db"],
  "message": "We run 40 nodes on bare metal.",
  "consent": true,
  "lang": "en",
  "_token": "ZGVtby1yZXF1ZXN0fDE3OTc1MDE2MDAwMDA.k3X…",
  "_website": "",
  "cf-turnstile-response": "0.Zm9v…",
  "_page": "https://aenix.io/book?utm_source=linkedin&utm_campaign=q1",
  "_referrer": "https://www.google.com/"
}
```

| Key | Meaning |
| --- | --- |
| `_token` | the `token` from the description, or the fresh one from the last 422 |
| `_website` | the honeypot: keep the field in the page hidden from people and send it empty |
| `cf-turnstile-response` | the Turnstile response, when `turnstile.required` |
| `_page`, `_referrer` | `location.href` and `document.referrer`; the server reads the campaign from the `utm_*` parameters of `_page` |
| `_utm_source` … `_utm_term` | the campaign given explicitly, when the site keeps it elsewhere |

A multiselect is a list of values, a checkbox or consent `true` or `false`,
a `speakers` field a list of objects with `name`, `email` and `bio`. A
form-encoded body works too: repeated keys for a multiselect and
`co.0.name`, `co.0.email`, `co.0.bio` for the first co-speaker of a field
keyed `co`.

### Answers

| Status | Body | What the site shows |
| --- | --- | --- |
| 200 | `{"ok": true, "thank_you": "…", "submission_id": "…"}` | the thank-you text instead of the form |
| 200 | `{"ok": true, "redirect_url": "https://aenix.io/thanks", "submission_id": "…"}` | `location.href = redirect_url` |
| 200 | adds `"download": {"title": "…", "files": [{"label": "PDF", "url": "…"}]}, "download_label": "Your download"` | the download links under the thank-you |
| 200 | adds `"edit_url": "https://aemarket.aenix.io/f/cfp/edit/…", "edit_text": "You can change your answers until …"` | the private edit link with its sentence (a form with a deadline; the redirect is not followed then) |
| 422 | `{"ok": false, "errors": {"email": "Enter a valid email address.", "_form": "…"}, "token": "…"}` | each message next to the field with that key, `_form` above the form; replace the token with the new one |
| 410 | `{"ok": false, "closed": true, "errors": {"_form": "This form closed on …"}}` | the message instead of the form |
| 403 | `{"ok": false, "error": "origin not allowed"}`, without CORS headers | nothing: the browser blocks the answer, `fetch` rejects. Add the origin to `allowed_origins` |
| 404 | `{"ok": false, "error": "not found"}`, without CORS headers | nothing: `fetch` rejects. The form was switched off; the next `GET /f/{slug}.json` says so |
| 429 | `{"ok": false, "error": "too many submissions, try again later"}` with `Retry-After` | ask to try again later |
| 400 | `{"ok": false, "error": "cannot read the submission"}` | a bug in the site's script |
| 500 | `{"ok": false, "errors": {"_form": "Something went wrong. Please try again in a minute."}}` | the message above the form |

The messages are in the form's language (English, Russian, German; English for any other).
An expired, foreign or used-up token and a failed captcha come as a 422 with
`_form`, so the visitor can send again with the fresh token.

A submission the guard takes for spam (a filled honeypot) also gets 200,
without `submission_id`: the sender sees a success and the CRM stores the
submission as spam. A form sent sooner than three seconds after the token
was issued is accepted and held for review.

### What happens on the server

The submission goes through the same path as one from our own page: the
answers are checked by the form's rules, the person, company and deal are
created or matched, the form's `notify` users get a notification in aemarket (and a mail when the service mailbox is set), and the
confirmation or download mail goes to the sender. Nothing about the
notifications is set on the site.

## Turnstile

When the server has a Turnstile secret, every submission needs a response.
Load the widget script once and render it inside the form with the site key
from the description; the widget puts its response into a hidden input
named `cf-turnstile-response`, which the site copies into the JSON body.
The widget needs the site's hostname in the Turnstile site settings in the
Cloudflare dashboard.

```html
<script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>
<div class="cf-turnstile" data-sitekey="0x4AAAAAAA…"></div>
```

## A minimal site-rendered form

The site's own markup, keyed by the form's field keys, and a script that
fetches the token and posts the answers:

```html
<form id="demo" novalidate>
  <p class="form-error" data-error-for="_form" role="alert"></p>
  <label>Your name <input name="name" autocomplete="name" required></label>
  <p data-error-for="name"></p>
  <label>Work email <input name="email" type="email" autocomplete="email" required></label>
  <p data-error-for="email"></p>
  <label><input name="consent" type="checkbox" value="true" required> I agree to the privacy policy</label>
  <p data-error-for="consent"></p>
  <div style="position:absolute;left:-10000px" aria-hidden="true">
    <input name="_website" tabindex="-1" autocomplete="off">
  </div>
  <div class="cf-turnstile-slot"></div>
  <button type="submit">Send</button>
</form>
<script>
(async function () {
  var server = "https://aemarket.aenix.io", slug = "demo-request";
  var form = document.getElementById("demo");
  var res = await fetch(server + "/f/" + slug + ".json");
  if (!res.ok) { form.replaceWith("This form is not available."); return; }
  var schema = await res.json();
  if (schema.closed) { form.replaceWith(schema.closed_message); return; }
  var token = schema.token;
  if (schema.turnstile.required) {
    var w = document.createElement("div");
    w.className = "cf-turnstile";
    w.dataset.sitekey = schema.turnstile.site_key;
    form.querySelector(".cf-turnstile-slot").appendChild(w);
    var s = document.createElement("script");
    s.src = "https://challenges.cloudflare.com/turnstile/v0/api.js";
    s.async = true;
    document.head.appendChild(s);
  }

  form.addEventListener("submit", async function (e) {
    e.preventDefault();
    form.querySelectorAll("[data-error-for]").forEach(function (p) { p.textContent = ""; });
    var body = { _page: location.href, _referrer: document.referrer };
    body[schema.token_field] = token;
    schema.fields.forEach(function (f) {
      if (f.type === "hidden") { body[f.key] = f.default || ""; return; }
      var inputs = form.querySelectorAll('[name="' + f.key + '"]');
      if (!inputs.length) return;
      if (f.type === "checkbox" || f.type === "consent") body[f.key] = inputs[0].checked;
      else if (f.type === "multiselect") body[f.key] = Array.from(inputs).filter(function (i) { return i.checked; }).map(function (i) { return i.value; });
      else body[f.key] = inputs[0].value;
    });
    body[schema.honeypot_field] = form.elements[schema.honeypot_field].value;
    if (schema.turnstile.required) {
      var t = form.querySelector('[name="' + schema.turnstile.response_field + '"]');
      body[schema.turnstile.response_field] = t ? t.value : "";
    }

    var r = await fetch(schema.endpoint, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Accept": "application/json" },
      body: JSON.stringify(body)
    });
    var out = await r.json().catch(function () { return {}; });
    if (r.ok && out.ok) {
      if (out.redirect_url) { location.href = out.redirect_url; return; }
      var done = document.createElement("div");
      var p = document.createElement("p");
      p.textContent = out.thank_you;
      done.appendChild(p);
      if (out.edit_url) {
        var a = document.createElement("a");
        a.href = out.edit_url;
        a.textContent = out.edit_text;
        done.appendChild(a);
      }
      form.replaceWith(done);
      return;
    }
    if (out.token) token = out.token;
    var errors = out.errors || { _form: schema.words.failed };
    Object.keys(errors).forEach(function (k) {
      var p = form.querySelector('[data-error-for="' + k + '"]') || form.querySelector('[data-error-for="_form"]');
      p.textContent = errors[k];
    });
    if (window.turnstile) window.turnstile.reset();
  });
})();
</script>
```

The text from the server goes into the page through `textContent` only:
labels, help texts and messages are plain text.
