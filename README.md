# Daily Newspaper

A personal newspaper that lands on your Kindle every morning.

**The problem:** you highlight the ideas you care about on your Kindle, and then the good articles about them scroll past on Hacker News while you're busy. Reading them on a phone means tabs, ads and pop-ups.

**The solution:** every morning at 6am UTC, a job reads your Kindle highlights and the Hacker News front page, and an OpenAI model acts as your editor: it picks the stories that connect to what you've been reading and says why. The app strips each article down to clean text, binds them into an EPUB with a newspaper front page, and emails it to your Kindle. The same paper is a web page too, with the EPUB as a download for any e-reader.

## How it works

```mermaid
flowchart LR
    you(["You"]) -- "upload Kindle highlights" --> web

    subgraph cloud["Laravel Cloud"]
        scheduler["Scheduler<br/>6am UTC every day"]
        compute["Compute<br/>./app edition"]
        web["Compute<br/>./app (web edition)"]
        bucket[("Bucket<br/>highlights + EPUBs")]
        db[("MySQL<br/>papers")]
    end

    hn["Hacker News"]
    sites["Article websites"]
    openai["OpenAI"]
    resend["Resend"]
    kindle["Kindle"]
    browser["Browser"]

    web -- "save exports" --> bucket
    scheduler -- "1. trigger the job" --> compute
    bucket -- "2. read highlights" --> compute
    hn -- "2. read front page" --> compute
    compute -- "3. pick and rank stories" --> openai
    sites -- "4. download and clean articles" --> compute
    compute -- "5. store the EPUB" --> bucket
    compute -- "5. store the paper" --> db
    compute -- "6. email the EPUB" --> resend
    resend -- "Send to Kindle" --> kindle
    db -- "today's paper" --> web
    bucket -- "EPUB download" --> web
    web --> browser
```

1. **Trigger:** the Laravel Cloud scheduler runs `./app edition` at 6am UTC.
2. **Gather:** the job reads every Kindle export from the bucket and today's Hacker News front page, skipping Ask HN posts and stories sent in the last 14 days.
3. **Curate:** OpenAI gets your book list, a random sample of 40 highlights and notes (a new sample each morning, so no two papers look alike), and the numbered stories. It answers in strict JSON: 15 stories ranked best first, each with a section and one line on why it's worth your time, plus an editor's note, a highlight to open the paper with, and the books that shaped the picks. Picks with a story number out of range or repeated are dropped. Without an `OPENAI_API_KEY` the paper still goes out, with the front page in its own order.
4. **Download:** picks are fetched one at a time, in rank order, until the paper holds 10 articles. Each page is cut down to the article and cleaned to strict XHTML. Error pages, PDFs and anything under 300 words (paywalls and teasers) are skipped with the reason logged, which is why the model picks reserves. The run fails if fewer than 3 articles make it.
5. **Store:** the EPUB goes to the bucket, then the paper goes to MySQL as one row.
6. **Deliver:** Resend emails the EPUB to your Kindle's address and Amazon delivers it. If email is not configured, this step is skipped and the paper is on the web only.

Where things live:

| Where | What | Why there |
| --- | --- | --- |
| Bucket `sources/kindle/` | Your Kindle exports, one JSON file per book | Files in, files out. Adding a source is adding a file |
| Bucket `papers/` | The EPUBs, one per day | Files the Kindle email and the download link need |
| MySQL `papers` | One row per day: the date and the whole paper as JSON | The web edition reads it, and recent stories are not repeated |

One binary does three jobs:

| Command | What it does | On Laravel Cloud |
| --- | --- | --- |
| `./app` | Serves the web edition on `PORT` (default 8080), with `/up` for the health check | Start command |
| `./app migrate` | Creates the `papers` table | Deploy command |
| `./app edition` | Builds and sends today's paper, replacing it if it exists | Scheduled command, `0 6 * * *` |

The web edition has three pages: `/` shows the latest paper, `/epub` downloads its EPUB, and `/sources` takes your Kindle exports.

## Kindle exports

Upload one JSON file per book on `/sources`. Uploading a book again replaces it.

```json
{
  "asin": "B00TEST001",
  "title": "The Pragmatic Programmer",
  "authors": "David Thomas, Andrew Hunt",
  "highlights": [
    { "text": "Don't live with broken windows.", "note": "Applies to codebases and teams." }
  ]
}
```

A file without an `asin` or `title` is rejected.

## Running it locally

You need Go 1.26, a MySQL database and an S3 compatible bucket. To use the Laravel Cloud ones, turn on the database's public endpoint.

```sh
cp .env.example .env   # then fill it in
go run ./cmd migrate   # create the table
go run ./cmd           # web edition on http://localhost:8080
go run ./cmd edition   # build (and send) today's paper
```

## Configuration

Everything comes from environment variables. Laravel Cloud injects the database, bucket and email ones when those resources are attached.

| Variable | Needed | What it is |
| --- | --- | --- |
| `DATABASE_URL` | Yes | `mysql://user:password@host:3306/database` |
| `AWS_BUCKET`, `AWS_ENDPOINT_URL`, `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | Yes | The bucket. `AWS_REGION` is used when set, otherwise `auto` |
| `OPENAI_API_KEY` | No | Without it the front page is used in its own order |
| `RESEND_API_KEY`, `MAIL_FROM_ADDRESS`, `KINDLE_EMAIL` | No | All three turn on the email to your Kindle. `MAIL_FROM_NAME` is used when set |
| `PAPER_NAME` | No | The name on the front page. Defaults to "The Morning Paper" |
| `PORT` | No | Defaults to 8080 |

Amazon drops mail from unknown senders. Add `MAIL_FROM_ADDRESS` to the approved list in *Manage Your Content and Devices → Preferences → Personal Document Settings*, where you'll also find your `@kindle.com` address for `KINDLE_EMAIL`.

## Deploying to Laravel Cloud

Attach a MySQL database, a bucket and email (Resend) to the environment, then set:

| Setting | Value |
| --- | --- |
| Build command | `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o app ./cmd` |
| Deploy command | `./app migrate` |
| Start command | `./app` |
| Health check | `/up` |
| Scheduled command | `./app edition`, custom cron `0 6 * * *` |

Schedules run in UTC, so 6am UTC moves by an hour against your local time when daylight saving changes. A scheduled run has a 30 minute limit; the job stops itself at 25 minutes so the failure shows up in the logs.
