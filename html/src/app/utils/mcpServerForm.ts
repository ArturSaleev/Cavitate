import type { ServerFormState, ServerStatus } from '../types';

export function serverStatusToForm(server: ServerStatus): ServerFormState {
    const args = Array.isArray(server.args) && server.args.length > 0 ? server.args : [''];
    const envVars =
        Array.isArray(server.env_vars) && server.env_vars.length > 0
            ? server.env_vars
            : [{key: '', value: ''}];
    const envPassthrough =
        Array.isArray(server.env_passthrough) && server.env_passthrough.length > 0
            ? server.env_passthrough
            : [''];
    const headers =
        Array.isArray(server.headers) && server.headers.length > 0
            ? server.headers
            : [{key: '', value: ''}];
    const oauthScopes =
        Array.isArray(server.oauth_scopes) && server.oauth_scopes.length > 0
            ? server.oauth_scopes
            : [''];
    const headerEnvVars =
        Array.isArray(server.header_env_vars) && server.header_env_vars.length > 0
            ? server.header_env_vars
            : [{key: '', value: ''}];

    return {
        name: server.name,
        transport: server.transport === 'http_stream' ? 'http_stream' : 'stdio',
        command: server.command,
        args,
        env_vars: envVars,
        env_passthrough: envPassthrough,
        working_dir: server.working_dir,
        url: server.url,
        bearer_token_env_var: server.bearer_token_env_var,
        headers,
        header_env_vars: headerEnvVars,
        auth_type: server.auth_type === 'oauth2' ? 'oauth2' : 'none',
        oauth_provider: server.oauth_provider,
        oauth_authorize_url: server.oauth_authorize_url,
        oauth_token_url: server.oauth_token_url,
        oauth_refresh_url: server.oauth_refresh_url,
        oauth_client_id: server.oauth_client_id,
        oauth_client_secret: server.oauth_client_secret,
        oauth_scopes: oauthScopes,
        auto_start: server.auto_start,
    };
}
