// Fork (Claude connector access) -- integrations listmonk/CONNECTOR-ACCESS-SPEC I5: the User form's
// switch (type user only) and the save body carrying connector_access; the Users page's Claude
// column (a check for on, blank for off and for API users). Run: node --test src/userForm.test.mjs.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { connectorChecked, hasConnectorSwitch, userPayload } from './userForm.mjs'; // eslint-disable-line import/extensions

const base = {
  username: 'kbrophy', email: 'k@example.test', name: 'K', password: '', passwordLogin: true, type: 'user', status: 'enabled', userRoleId: 2, listRoleId: '',
};

test('I5: the save body carries connector_access from the camel-cased form field', () => {
  assert.equal(userPayload({ ...base, connectorAccess: true }).connector_access, true);
  assert.equal(userPayload({ ...base, connectorAccess: false }).connector_access, false);
  // A new user (no field yet) saves off, never an absent key.
  const fresh = userPayload(base);
  assert.equal('connector_access' in fresh, true);
  assert.equal(fresh.connector_access, false);
  // An API user always saves off.
  assert.equal(userPayload({ ...base, type: 'api', connectorAccess: true }).connector_access, false);
  // The existing keys are unchanged.
  assert.deepEqual(
    [fresh.password_login, fresh.user_role_id, fresh.list_role_id],
    [true, 2, null],
  );
});

test('I5: the switch is for type user only', () => {
  assert.equal(hasConnectorSwitch('user'), true);
  assert.equal(hasConnectorSwitch('api'), false);
});

test('I5: the Users column -- check for on, blank for off and for API users', () => {
  assert.equal(connectorChecked({ type: 'user', connectorAccess: true }), true);
  assert.equal(connectorChecked({ type: 'user', connectorAccess: false }), false);
  assert.equal(connectorChecked({ type: 'api', connectorAccess: true }), false);
  assert.equal(connectorChecked(null), false);
});

test('I5: the views use these helpers (the form switch is v-if on type, both saves use userPayload)', () => {
  const form = readFileSync(new URL('./views/UserForm.vue', import.meta.url), 'utf8');
  assert.match(form, /<b-field v-if="hasConnectorSwitch\(form\.type\)"[^>]*>\s*<b-switch v-model="form\.connectorAccess"/);
  assert.match(form, /connectorAccess: false,/);
  assert.equal((form.match(/userPayload\(this\.form\)/g) || []).length, 2);
  const page = readFileSync(new URL('./views/Users.vue', import.meta.url), 'utf8');
  assert.match(page, /v-if="connectorChecked\(props\.row\)"/);
  // Not sortable.
  assert.doesNotMatch(page.match(/<b-table-column[^>]*field="connector_access"[^>]*>/)[0], /sortable/);
});
