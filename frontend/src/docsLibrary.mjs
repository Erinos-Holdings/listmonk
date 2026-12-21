// Fork (the documentation library; user 2026-11-29). The ONE roster of the internal documentation
// pages (frontend/public/docs/<slug>.html, served to a logged-in user by /admin/docs/:page --
// cmd/handlers.go AdminDoc): the Analysis hub first, then the guides alphabetical by English label
// (docsLibrary.test.mjs asserts it). The contents column, the Usage guide's links and every
// <doc-link> read this list, so a page is named once. `label` is an i18n key. The library page has
// two tabs (integrations DOCS-TABS-SPEC D2): Guides lists guidePages() then the upstream manual
// (EXTERNAL_DOCS), Analysis lists the hub then its analyses -- only the column's display splits, the
// roster stays one. The left navigation carries one Documentation item and lists no page (user
// 2026-12-04); it returns to the last Documentation location of the browser session, else the first
// guide (DOCS-PAGE-STATE-SPEC D3, docState.mjs::entrySlug).

//
// The `analysis` page is the hub of decision analyses (user 2026-12-01): each analysis is its own
// page, public/docs/analysis-<brand>-<topic>.html, listed only in the hub's brand-grouped table of
// contents, never here -- ANALYSIS_PREFIX names them (docsLibrary.test.mjs keeps the hub and the
// files in step). It is labelled "Analysis" and heads the Analysis tab (DOCS-TABS-SPEC D3).
export const DOC_PAGES = Object.freeze([
  Object.freeze({ slug: 'analysis', label: 'docs.analysis' }),
  Object.freeze({ slug: 'ai-journey-campaigns', label: 'docs.aiJourneys' }),
  Object.freeze({ slug: 'ai-inspect', label: 'docs.aiInspect' }),
  Object.freeze({ slug: 'audience', label: 'docs.audience' }),
  Object.freeze({ slug: 'bounces', label: 'docs.bounces' }),
  Object.freeze({ slug: 'brand-access', label: 'docs.brandAccess' }),
  Object.freeze({ slug: 'brand-affiliates', label: 'docs.brandAffiliates' }),
  Object.freeze({ slug: 'building-an-email', label: 'docs.buildingAnEmail' }),
  Object.freeze({ slug: 'campaign-mode', label: 'docs.campaignMode' }),
  // `only` (user 2026-12-10): shown to that username alone, hard-coded by decision. The server
  // refuses the page to everyone else (cmd/docs_private.go); keep the two in step.
  Object.freeze({ slug: 'klaviyo-comparison', label: 'docs.klaviyoComparison', only: 'rjackson' }),
  Object.freeze({ slug: 'deliverability', label: 'docs.deliverability' }),
  Object.freeze({ slug: 'claude-team-account', label: 'docs.claudeTeam' }),
  Object.freeze({ slug: 'automations', label: 'docs.automations' }),
  Object.freeze({ slug: 'lifecycle-sources', label: 'docs.journeyEvidence' }),
  Object.freeze({ slug: 'language-clone', label: 'docs.languageClone' }),
  Object.freeze({ slug: 'matrices', label: 'docs.matrices' }),
  Object.freeze({ slug: 'campaign-analytics', label: 'docs.campaignAnalytics' }),
  Object.freeze({ slug: 'sending-a-campaign', label: 'docs.sendingACampaign' }),
  Object.freeze({ slug: 'shop-link-attribution', label: 'docs.shopLinks' }),
  Object.freeze({ slug: 'signing-in', label: 'docs.signingIn' }),
  Object.freeze({ slug: 'sms-admin', label: 'docs.smsAdmin' }),
  Object.freeze({ slug: 'sunset-policy', label: 'docs.sunsetPolicy' }),
  Object.freeze({ slug: 'translation-standard', label: 'docs.translationStandard' }),
  Object.freeze({ slug: 'unsubscribes', label: 'docs.unsubscribes' }),
  Object.freeze({ slug: 'utm-tracking', label: 'docs.utmTracking' }),
  Object.freeze({ slug: 'views-and-opens', label: 'docs.viewsAndOpens' }),
  Object.freeze({ slug: 'not-receiving', label: 'docs.notReceiving' }),
]);

export const ANALYSIS_PREFIX = 'analysis-';

// The analyses (user 2026-12-04): the Analysis tab's contents column lists them under the hub,
// grouped by brand, always expanded (DOCS-TABS-SPEC D3), and each has its own address (/documentation/<slug>), so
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

// integrations DOCS-TABS-SPEC D2 -- the library's tab for a slug, from the address only: the hub
// and every analysis → 'analysis', every other roster page → 'guides', an unknown slug → null.
export const docTab = (slug) => {
  if (slug === ANALYSIS_HUB || analysisPage(slug)) {
    return 'analysis';
  }
  return docPage(slug) ? 'guides' : null;
};

// The Guides tab's pages: the roster minus the hub, in roster order (alphabetical by English
// label). The first is the Guides tab's default target and the /documentation fallback.
export const guidePages = () => DOC_PAGES.filter((d) => d.slug !== ANALYSIS_HUB);

// The guides the contents column lists for a username: guidePages() minus other people's `only` pages.
export const guidePagesFor = (username) => guidePages().filter((d) => !d.only || d.only === username);

// DOCS-TABS-SPEC D2 -- the Guides tab opens the last guide viewed in this browser session: each guide
// shown writes its slug to sessionStorage under LAST_GUIDE_PREF (the tab itself is never stored). The /documentation redirect does not read it: it returns to the last
// location of any tab (page.docs, DOCS-PAGE-STATE-SPEC D3).
export const LAST_GUIDE_PREF = 'docs.lastGuide';

// The Guides tab's target: the stored slug when it is a guide, else the first guide (the hub, an
// analysis, a stale or unknown value, or nothing stored).
export const guideTarget = (stored) => (docTab(stored) === 'guides' ? stored : guidePages()[0].slug);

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
