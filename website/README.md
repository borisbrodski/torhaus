# website

The site at [torhaus.openbrod.org](https://torhaus.openbrod.org), as plain files.

There is **no build step and no dependency**: HTML, one stylesheet, one small
script, and images. A project whose whole argument is that dependencies are an
attack surface should not need four hundred packages to show a landing page.

```
website/
  index.html          the page
  CNAME               the custom domain for GitHub Pages
  assets/css/site.css
  assets/js/site.js   header state and fade-in on scroll; the page works without it
  assets/img/         what the page loads (webp, favicons, share image)
  assets/brand/       the logo source: the layers and the animation it came from
```

## The logo

The mark is built from layers, so it can be animated without a video: the cloud
drifts in, the bars rise one by one, the shield settles in front, and a ring
pulses out of the target. Everything is CSS; `prefers-reduced-motion: reduce`
turns it into the static logo. The original layers and the generated animation
are kept in `assets/brand/`.

## Deployment

A push to `main` that touches `website/**` runs `.github/workflows/pages.yml`,
which uploads this directory as-is to GitHub Pages. The actions are pinned to
commit hashes.

To look at it locally, any static server will do:

```sh
python3 -m http.server -d website 8000
```
