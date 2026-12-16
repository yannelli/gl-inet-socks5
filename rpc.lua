local uci = require 'uci'
local json = require 'cjson'
local M = {}
local state_file = '/var/run/autosocks.json'

local modes = { wireguard = true, tailscale = true, both = true, tcp = true }

local function valid(p)
    if type(p) ~= 'table' or type(p.host) ~= 'string' or type(p.port) ~= 'number'
        or p.port < 1 or p.port > 65535 or p.port % 1 ~= 0
        or not modes[p.mode] then return false end
    if p.host == '' then return true end
    if not p.host:match('^%d+%.%d+%.%d+%.%d+$') then return false end
    for part in p.host:gmatch('%d+') do
        if #part > 3 or tonumber(part) > 255 or (#part > 1 and part:sub(1,1) == '0') then return false end
    end
    local first = tonumber(p.host:match('^%d+'))
    return first > 0 and first < 224 and first ~= 127
end

local function status(config)
    local file = io.open(state_file, 'r')
    if file then
        local ok, s = pcall(json.decode, file:read('*a'))
        file:close()
        if ok and type(s) == 'table' and type(s.updated) == 'number' and math.abs(os.time() - s.updated) < 65
            and s.config and s.config.Mode == config.mode and s.config.Host == config.host
            and tonumber(s.config.Port) == config.port and (s.config.Enabled == '1') == config.enabled then
            s.config = nil
            return s
        end
    end
    if not config.enabled then return { state = 'disabled', message = 'Auto SOCKS is off.' } end
    return { state = 'checking', message = 'Waiting for the Auto SOCKS service.' }
end

function M.get_config()
    local c = uci.cursor()
    local config = {
        enabled = c:get('autosocks', 'main', 'enabled') == '1',
        host = c:get('autosocks', 'main', 'host') or '',
        port = tonumber((c:get('autosocks', 'main', 'port'))) or 1080,
        mode = c:get('autosocks', 'main', 'mode') or 'wireguard'
    }
    config.status = status(config)
    return config
end

function M.set_config(p)
    if not valid(p) or type(p.enabled) ~= 'boolean' then return { error = 'Check the IPv4 address, port and mode.' } end
    local c = uci.cursor()
    if p.host == '' then c:delete('autosocks', 'main', 'host')
    elseif not c:set('autosocks', 'main', 'host', p.host) then return { error = 'Could not save the address.' } end
    if not c:set('autosocks', 'main', 'enabled', p.enabled and '1' or '0')
        or not c:set('autosocks', 'main', 'port', tostring(p.port))
        or not c:set('autosocks', 'main', 'mode', p.mode)
        or not c:commit('autosocks') then return { error = 'Could not save settings.' } end
    return { ok = true }
end

function M.test(p)
    if not valid(p) then return { error = 'Check the IPv4 address, port and mode.' } end
    local proc = ngx.pipe.spawn({'/usr/bin/autosocks', 'test', p.host, tostring(p.port), p.mode})
    if not proc then return { error = 'Could not start the proxy test.' } end
    proc:set_timeouts(1000, 14000, 1000, 14000)
    local data = proc:stdout_read_all()
    proc:wait()
    local ok, result = pcall(json.decode, data)
    if not ok then return { error = 'Proxy check timed out.' } end
    return result
end

return M
