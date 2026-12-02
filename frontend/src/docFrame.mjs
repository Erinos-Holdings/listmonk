// Fork (the documentation library in the app; user 2026-11-30). What a click on a link inside the
// in-app documentation frame (views/DocPage.vue) does. Pure, so it is tested without a browser.
//   href    -- the anchor's resolved absolute URL (a.href)
//   origin  -- the app's origin (window.location.origin)
//   raw     -- the anchor's attribute as written (a.getAttribute('href'))
//   current -- the roster slug the app's route shows (DocPage's page). A link to that same page
//              loads in the frame: the frame may be showing a page off the roster (an analysis
//              opened from the _Analysis hub, user 2026-12-01), and a router push to the route
//              already shown does nothing.
// Returns one of:
//   { kind: 'route', to }   -- push `to` on the app's router: another roster page, or an admin screen
//                              (a screen must never load the whole app inside the frame)
//   { kind: 'frame' }       -- leave it to the frame (an in-page #anchor, a static asset)
//   { kind: 'external', href } -- open in a new tab (another site, mailto:, ...)
import { docPage } from './docsLibrary.mjs'; // eslint-disable-line import/extensions

const ADMIN = '/admin';

// eslint-disable-next-line import/prefer-default-export
export function docLinkAction(href, origin, raw, current) {
  if (typeof raw === 'string' && raw.startsWith('#')) {
    return { kind: 'frame' };
  }
  let u;
  try {
    u = new URL(href);
  } catch (e) {
    return { kind: 'frame' };
  }
  if (u.origin !== origin) {
    return { kind: 'external', href: u.href };
  }
  const p = u.pathname;
  const m = p.match(/^\/admin\/docs\/([a-z0-9-]+)\/?$/);
  if (m) {
    return docPage(m[1]) && m[1] !== current
      ? { kind: 'route', to: { name: 'doc', params: { slug: m[1] } } }
      : { kind: 'frame' };
  }
  if (p.startsWith(`${ADMIN}/static/`)) {
    return { kind: 'frame' };
  }
  if (p === ADMIN || p.startsWith(`${ADMIN}/`)) {
    return { kind: 'route', to: `${p.slice(ADMIN.length) || '/'}${u.search}${u.hash}` };
  }
  // Same origin, outside the app (a public page): a new tab, never inside the frame.
  return { kind: 'external', href: u.href };
}
