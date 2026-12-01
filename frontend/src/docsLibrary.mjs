// Fork (the documentation library; user 2026-11-29). The ONE roster of the internal documentation
// pages (frontend/public/docs/<slug>.html, served to a logged-in user by /admin/docs/:page --
// cmd/handlers.go AdminDoc), in the order the left navigation's Documentation group shows them:
// alphabetical by English label (user 2026-12-01; docsLibrary.test.mjs asserts it). The group, the
// Usage guide's links and every <doc-link> read this list, so a page is named once. `label` is an
// i18n key. The last navigation entry, the upstream manual, is EXTERNAL_DOCS -- always last.

export const DOC_PAGES = Object.freeze([
  Object.freeze({ slug: 'ai-journey-campaigns', label: 'docs.aiJourneys' }),
  Object.freeze({ slug: 'ai-inspect', label: 'docs.aiInspect' }),
  Object.freeze({ slug: 'audience', label: 'docs.audience' }),
  Object.freeze({ slug: 'brand-affiliates', label: 'docs.brandAffiliates' }),
  Object.freeze({ slug: 'lifecycle-sources', label: 'docs.journeyEvidence' }),
  Object.freeze({ slug: 'shop-link-attribution', label: 'docs.shopLinks' }),
  Object.freeze({ slug: 'sms-admin', label: 'docs.smsAdmin' }),
  Object.freeze({ slug: 'sunset-policy', label: 'docs.sunsetPolicy' }),
]);

export const EXTERNAL_DOCS = Object.freeze({ href: 'https://listmonk.app/docs', label: 'docs.listmonkDocs' });

export const docHref = (slug) => `/admin/docs/${slug}`;

// The roster entry for a slug, or null (a <doc-link> for an unknown page renders nothing).
export const docPage = (slug) => DOC_PAGES.find((d) => d.slug === slug) || null;
