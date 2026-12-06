// Fork (the documentation library; user 2026-11-29). The ONE roster of the internal documentation
// pages (frontend/public/docs/<slug>.html, served to a logged-in user by /admin/docs/:page --
// cmd/handlers.go AdminDoc), in the order the library's contents column (views/DocPage.vue) shows
// them: the Analysis hub first, then the rest alphabetical by English label (integrations
// DOCS-ASK-SPEC §3.6; docsLibrary.test.mjs asserts it). The
// column, the Usage guide's links and every <doc-link> read this list, so a page is named once.
// `label` is an i18n key. The column's last entry, the upstream manual, is EXTERNAL_DOCS. The left
// navigation carries one Documentation item and lists no page (user 2026-12-04); it opens the
// first entry here.

//
// The `analysis` page is the hub of decision analyses (user 2026-12-01): each analysis is its own
// page, public/docs/analysis-<brand>-<topic>.html, listed only in the hub's brand-grouped table of
// contents, never here -- ANALYSIS_PREFIX names them (docsLibrary.test.mjs keeps the hub and the
// files in step). It is listed first, labelled "Analysis", with a divider below it and its analyses
// (DOCS-ASK-SPEC §3.6: the user asked for the divider in place of the underscore).
export const DOC_PAGES = Object.freeze([
  Object.freeze({ slug: 'analysis', label: 'docs.analysis' }),
  Object.freeze({ slug: 'ai-journey-campaigns', label: 'docs.aiJourneys' }),
  Object.freeze({ slug: 'ai-inspect', label: 'docs.aiInspect' }),
  Object.freeze({ slug: 'audience', label: 'docs.audience' }),
  Object.freeze({ slug: 'brand-access', label: 'docs.brandAccess' }),
  Object.freeze({ slug: 'brand-affiliates', label: 'docs.brandAffiliates' }),
  Object.freeze({ slug: 'building-an-email', label: 'docs.buildingAnEmail' }),
  Object.freeze({ slug: 'deliverability', label: 'docs.deliverability' }),
  Object.freeze({ slug: 'automations', label: 'docs.automations' }),
  Object.freeze({ slug: 'lifecycle-sources', label: 'docs.journeyEvidence' }),
  Object.freeze({ slug: 'matrices', label: 'docs.matrices' }),
  Object.freeze({ slug: 'campaign-analytics', label: 'docs.campaignAnalytics' }),
  Object.freeze({ slug: 'sending-a-campaign', label: 'docs.sendingACampaign' }),
  Object.freeze({ slug: 'shop-link-attribution', label: 'docs.shopLinks' }),
  Object.freeze({ slug: 'signing-in', label: 'docs.signingIn' }),
  Object.freeze({ slug: 'sms-admin', label: 'docs.smsAdmin' }),
  Object.freeze({ slug: 'sunset-policy', label: 'docs.sunsetPolicy' }),
  Object.freeze({ slug: 'unsubscribes', label: 'docs.unsubscribes' }),
  Object.freeze({ slug: 'not-receiving', label: 'docs.notReceiving' }),
]);

export const ANALYSIS_PREFIX = 'analysis-';

// The analyses (user 2026-12-04): the contents column lists them under _Analysis, grouped by brand,
// while the hub or one of them is open, and each has its own address (/documentation/<slug>), so
// Back, reload and a shared link land on it. Same order as the hub: brands A-Z, newest first
// within a brand. `title` is the short name the column shows (the pages are English-only, so it is
// plain text, not an i18n key). docsLibrary.test.mjs keeps this list, the files and the hub in step.
export const ANALYSIS_PAGES = Object.freeze([
  Object.freeze({ slug: 'analysis-joybelle-glue-replenish', brand: 'JoyBelle', title: 'Glue reminder timing' }),
]);

export const ANALYSIS_HUB = 'analysis';

export const EXTERNAL_DOCS = Object.freeze({ href: 'https://listmonk.app/docs', label: 'docs.listmonkDocs' });

export const docHref = (slug) => `/admin/docs/${slug}`;

// integrations DOCS-ASK-SPEC §3.5 -- the documentation pages' type scale, one place: body 15px/1.55,
// h1 22px, h2 18px, h3 15px at weight 600, the lede 15px; every other heading-like size (card
// titles, numbered-flow markers, eyebrows) at most 18px, and nothing on a page larger than h1.
// Headings use the body sans. docsLibrary.test.mjs checks every public/docs page against it.
export const DOC_TYPE_SCALE = Object.freeze({
  body: '15px',
  bodyLineHeight: '1.55',
  h1: '22px',
  h2: '18px',
  h3: '15px',
  h3Weight: '600',
  lede: '15px',
  maxHeadingLikePx: 18,
});

// The roster entry for a slug, or null (a <doc-link> for an unknown page renders nothing).
export const docPage = (slug) => DOC_PAGES.find((d) => d.slug === slug) || null;

// The analysis for a slug, or null.
export const analysisPage = (slug) => ANALYSIS_PAGES.find((d) => d.slug === slug) || null;

// Whether the library can show a slug at its own address: a roster page or an analysis.
export const isDocSlug = (slug) => !!(docPage(slug) || analysisPage(slug));

// The contents column's analyses, grouped by brand in roster order: [{ brand, pages }].
export const analysisGroups = () => ANALYSIS_PAGES.reduce((out, p) => {
  const last = out[out.length - 1];
  if (last && last.brand === p.brand) {
    last.pages.push(p);
  } else {
    out.push({ brand: p.brand, pages: [p] });
  }
  return out;
}, []);
