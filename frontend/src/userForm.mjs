// Fork (Claude connector access, integrations listmonk/CONNECTOR-ACCESS-SPEC D3) -- the User form's
// save body and the Users page's Claude cell, as pure functions (userForm.test.mjs).

// The switch is shown, and the column checked, for type user only; an API user never has it.
export const hasConnectorSwitch = (type) => type === 'user';

// The body POST /api/users and PUT /api/users/:id receive. The form holds camel-cased fields (the
// API's responses are camel-cased); the server reads the snake-cased keys.
export function userPayload(form) {
  return {
    ...form,
    password_login: form.passwordLogin,
    user_role_id: form.userRoleId,
    list_role_id: form.listRoleId || null,
    connector_access: hasConnectorSwitch(form.type) && form.connectorAccess === true,
  };
}

// The Users page's Claude column: a check when on; blank when off and for API users.
export const connectorChecked = (row) => !!row && hasConnectorSwitch(row.type) && row.connectorAccess === true;
