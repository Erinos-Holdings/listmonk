// Fork (brand opt-out guard, integrations listmonk/BRAND-OPTOUT-GUARD-SPEC D9/D10 -- the UI half of
// I12/I13; the server is the authority). Run: node --test src/brandOptoutAccess.test.mjs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  manageBrands,
  canCreateList,
  isBrandScopedListCreator,
  canImport,
  isBrandScopedImporter,
} from './accessPolicy.mjs'; // eslint-disable-line import/extensions

const profile = (id, permissions, brands) => ({
  userRole: { id, permissions },
  listRole: brands === undefined ? null : { lists: [], brands },
});

const megan = profile(20, ['campaigns:get', 'campaigns:manage'], [
  { brand: 'acme', level: 'manage' },
  { brand: 'zeta', level: 'analytics' },
  { brand: null, level: 'analytics' },
  { brand: 'acme', level: 'manage' },
]);
const allBrandsOnly = profile(21, ['campaigns:get'], [{ brand: null, level: 'analytics' }, { brand: null, level: 'manage' }]);
const staff = profile(2, ['lists:manage_all', 'subscribers:import'], []);
const superAdmin = profile(1, []);
const noRole = profile(30, ['campaigns:get']);

test('manageBrands: manage grants on a brand only, deduped; All-brands and analytics never count', () => {
  assert.deepEqual(manageBrands(megan), ['acme']);
  assert.deepEqual(manageBrands(allBrandsOnly), []);
  assert.deepEqual(manageBrands(noRole), []);
  assert.deepEqual(manageBrands(null), []);
  assert.deepEqual(manageBrands({ listRole: { brands: 'x' } }), []);
});

test('list create: a brand manager may (scoped); lists:manage_all and Super Admin unchanged (not scoped)', () => {
  assert.equal(canCreateList(megan), true);
  assert.equal(isBrandScopedListCreator(megan), true);
  assert.equal(canCreateList(staff), true);
  assert.equal(isBrandScopedListCreator(staff), false);
  assert.equal(canCreateList(superAdmin), true);
  assert.equal(isBrandScopedListCreator(superAdmin), false);
  assert.equal(canCreateList(allBrandsOnly), false);
  assert.equal(canCreateList(noRole), false);
  assert.equal(canCreateList(null), false);
});

test('import: a brand manager may (scoped); subscribers:import and Super Admin unchanged (not scoped)', () => {
  assert.equal(canImport(megan), true);
  assert.equal(isBrandScopedImporter(megan), true);
  assert.equal(canImport(staff), true);
  assert.equal(isBrandScopedImporter(staff), false);
  assert.equal(canImport(superAdmin), true);
  assert.equal(isBrandScopedImporter(superAdmin), false);
  assert.equal(canImport(allBrandsOnly), false);
  assert.equal(canImport(noRole), false);
});
