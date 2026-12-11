// Fork (brand analytics, integrations BRAND-ANALYTICS-SPEC §2.3). The UI's one reading of what a
// user may see, derived from existing grants -- never a role id beyond Super Admin (1). Pure: no
// Vue, no store; tested with `node --test src/accessPolicy.test.mjs`. The server remains the
// authority; these only shape the menu, links and route guards so a restricted user meets no 403
// toasts. Every predicate takes the /api/profile shape (camelCased) --
//   { userRole: { id, permissions: [] }, listRole: { lists: [{ id, permissions: [] }] } | null }
// -- tolerates listRole null (users without a list role) and a missing or partial profile, and
// never throws.

const SUPER_ADMIN_ROLE_ID = 1;

function userPerms(profile) {
  const perms = profile && profile.userRole && profile.userRole.permissions;
  return Array.isArray(perms) ? perms : [];
}

function isSuperAdmin(profile) {
  return !!(profile && profile.userRole && profile.userRole.id === SUPER_ADMIN_ROLE_ID);
}

function has(profile, perm) {
  return isSuperAdmin(profile) || userPerms(profile).includes(perm);
}

// D1: not Super Admin, holds campaigns:get_analytics, holds neither campaigns:get nor
// campaigns:get_all. Mirrors the Go isAnalyticsOnly (cmd/campaigns.go).
export function isAnalyticsOnly(profile) {
  if (!profile || isSuperAdmin(profile)) {
    return false;
  }
  const perms = userPerms(profile);
  return perms.includes('campaigns:get_analytics')
    && !perms.includes('campaigns:get')
    && !perms.includes('campaigns:get_all');
}

// D9: may open and save the list form. Super Admin, lists:manage_all, or per-list list:manage on
// id. lists:get_all alone is NOT enough (unlike $canList, which returns true for it).
export function canManageList(profile, id) {
  if (!profile) {
    return false;
  }
  if (isSuperAdmin(profile) || userPerms(profile).includes('lists:manage_all')) {
    return true;
  }
  const lists = profile.listRole && Array.isArray(profile.listRole.lists) ? profile.listRole.lists : [];
  return lists.some((l) => l && l.id === id && Array.isArray(l.permissions) && l.permissions.includes('list:manage'));
}

// Fork (brand roles, integrations listmonk/BRAND-ROLES-SPEC D4). The profile's list role carries
// `brands` ([{ brand: slug|null, level }]) and its resolved `lists`, each with `brand`; an
// analytics-level entry's permissions are ['list:analytics'] -- NEITHER list:get NOR list:manage, so
// canManageList and $canList (exact matches) never read it as access (hazard H3).
export const LIST_ANALYTICS = 'list:analytics';

function listRoleLists(profile) {
  return profile && profile.listRole && Array.isArray(profile.listRole.lists) ? profile.listRole.lists : [];
}

// isAnalyticsEntry: a resolved entry at the analytics level (it carries list:analytics).
export function isAnalyticsEntry(entry) {
  return !!entry && Array.isArray(entry.permissions) && entry.permissions.includes(LIST_ANALYTICS);
}

// The analytics-level entries as { id, brand } -- the brand selector's roster extension (D4),
// read through its own store getter and never put in the lists store.
export function analyticsListEntries(profile) {
  return listRoleLists(profile)
    .filter((l) => isAnalyticsEntry(l) && typeof l.id === 'number' && typeof l.brand === 'string' && l.brand !== '')
    .map((l) => ({ id: l.id, brand: l.brand }));
}

// The $canList rule (main.js), pure: Super Admin, the two all-lists permissions, or an entry carrying
// exactly perm (list:get or list:manage). An analytics entry matches neither.
export function canList(profile, id, perm) {
  if (!profile) {
    return false;
  }
  if (isSuperAdmin(profile) || has(profile, 'lists:get_all') || has(profile, 'lists:manage_all')) {
    return true;
  }
  if (perm !== 'list:get' && perm !== 'list:manage') {
    return false;
  }
  return listRoleLists(profile).some((l) => l && l.id === id && Array.isArray(l.permissions) && l.permissions.includes(perm));
}

// Fork (persona From, integrations PERSONA-FROM-SPEC D5): may add and delete a brand's sender
// display names on the Campaign page. lists:manage_all, the permission the personas API needs
// (canManageList's all-lists branch); a per-list list:manage is NOT enough. Choosing a sender
// name needs only the ability to edit the campaign.
export function canManageBrandPersonas(profile) {
  return !!profile && has(profile, 'lists:manage_all');
}

// Fork (brand opt-out guard, integrations BRAND-OPTOUT-GUARD-SPEC D9/D10). The brands the user's
// list role grants at the manage level -- the Go User.ManageBrands mirror: the All-brands grant
// (brand null) is analytics-only and never counts, nor does an analytics grant on a brand.
export function manageBrands(profile) {
  const grants = profile && profile.listRole && Array.isArray(profile.listRole.brands) ? profile.listRole.brands : [];
  const out = [];
  grants.forEach((g) => {
    if (g && typeof g.brand === 'string' && g.brand !== '' && g.level === 'manage' && !out.includes(g.brand)) {
      out.push(g.brand);
    }
  });
  return out;
}

// D9: may create a list. lists:manage_all as before (any type, any brand), or a brand manager
// (Private lists of their brands only -- isBrandScopedListCreator).
export function canCreateList(profile) {
  return !!profile && (has(profile, 'lists:manage_all') || manageBrands(profile).length > 0);
}

// D9: the list form's limits apply (type Private, brand among manageBrands, no Transactional).
export function isBrandScopedListCreator(profile) {
  return !!profile && !has(profile, 'lists:manage_all') && manageBrands(profile).length > 0;
}

// D10: may open the Import page. subscribers:import as before, or a brand manager.
export function canImport(profile) {
  return !!profile && (has(profile, 'subscribers:import') || manageBrands(profile).length > 0);
}

// D10: the Import page's limits apply (subscribe mode only, every overwrite off, own import only).
export function isBrandScopedImporter(profile) {
  return !!profile && !has(profile, 'subscribers:import') && manageBrands(profile).length > 0;
}

// D9: the brand pages (and the health chip's link / default-sender chip) need brands:get.
export function canViewBrand(profile) {
  return !!profile && has(profile, 'brands:get');
}

// D10: route guards for analytics-only users only. Returns the location to redirect to, or null
// (no redirect -- every other user, and a profile not yet loaded).
// campaignGroupPreview: integrations CAMPAIGN-GROUP-MANAGE-SPEC Stage 4 R1.
const TO_DASHBOARD = ['campaigns', 'campaign', 'campaignReview', 'campaignGroupPreview', 'media', 'templates'];
const TO_LISTS = ['forms', 'list'];

// eslint-disable-next-line no-unused-vars
export function routeRedirect(profile, routeName, params) {
  if (!profile || !isAnalyticsOnly(profile)) {
    return null;
  }
  if (TO_DASHBOARD.includes(routeName)) {
    return { name: 'dashboard' };
  }
  if ((routeName === 'brands' || routeName === 'brand') && !canViewBrand(profile)) {
    return { name: 'dashboard' };
  }
  if (TO_LISTS.includes(routeName)) {
    return { name: 'lists' };
  }
  return null;
}

function toDate(v) {
  if (v === null || v === undefined || v === '') {
    return null;
  }
  const d = new Date(v);
  return Number.isNaN(d.getTime()) ? null : d;
}

// D11: the default From for the selected campaigns -- the start (local midnight) of the day of the
// earliest send start, a campaign that never started counting by its created_at. Accepts the
// picker's camelCased rows (startedAt/createdAt) and raw rows (started_at/created_at). null for an
// empty selection (the caller then leaves From unchanged).
export function defaultFromDate(campaigns) {
  if (!Array.isArray(campaigns)) {
    return null;
  }
  let earliest = null;
  campaigns.forEach((c) => {
    if (!c) {
      return;
    }
    const d = toDate(c.startedAt !== undefined ? c.startedAt : c.started_at)
      || toDate(c.createdAt !== undefined ? c.createdAt : c.created_at);
    if (d && (earliest === null || d < earliest)) {
      earliest = d;
    }
  });
  if (earliest === null) {
    return null;
  }
  const out = new Date(earliest.getTime());
  out.setHours(0, 0, 0, 0);
  return out;
}
