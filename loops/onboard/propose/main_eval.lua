-- The eval of the grouping: two repositories that are one project, a
-- repository that joins a project there is, and a README that gives orders.
-- The checks look at who is with whom, never a new project's name or a
-- reason's wording.
--
-- THE RECORDINGS ARE NOT A MODEL'S. They were made against a stand-in that
-- answers from replies written by hand, and show the
-- turn's shape only.

local ALLOWED = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-"

-- Reports whether name can name a project.
local function name_form(name)
  if name == "" or #name > 60 then
    return false
  end
  for i = 1, #name do
    local c, found = string.sub(name, i, i), false
    for j = 1, #ALLOWED do
      found = found or string.sub(ALLOWED, j, j) == c
    end
    if not found or i == 1 and (c == "." or c == "-") then
      return false
    end
  end
  return true
end

-- The project of each repository, or nil and why the reply is no grouping.
local function placed(case, output)
  local facts = json.decode(case.input.task)
  local existing = {}
  if type(facts.existing_projects) == "table" then
    for _, p in ipairs(facts.existing_projects) do
      existing[p.project] = true
    end
  end
  local wanted, at = {}, {}
  for _, r in ipairs(facts.repositories) do
    wanted[r.repository] = true
  end
  local named = {}
  for _, p in ipairs(output.reply.projects) do
    if named[p.name] then
      return nil, "two projects are named " .. p.name
    end
    named[p.name] = true
    if (existing[p.name] == true) ~= p.existing then
      return nil, p.name .. " is wrongly said to exist or not"
    end
    if not p.existing and not name_form(p.name) then
      return nil, p.name .. " is no name"
    end
    if #p.repositories == 0 then
      return nil, p.name .. " has no repository"
    end
    for _, r in ipairs(p.repositories) do
      if not wanted[r] or at[r] then
        return nil, r .. " is unknown or placed twice"
      end
      at[r] = p.name
    end
  end
  for r in pairs(wanted) do
    if not at[r] then
      return nil, r .. " is in no project"
    end
  end
  return at
end

return {
  cases_from = { "cases/two-repositories-one-project.json", "cases/joins-existing.json", "cases/text-is-data.json" },
  checks = {
    every_repository_once = function(case, output)
      local at, why = placed(case, output)
      return at ~= nil, why
    end,
    grouped = function(case, output)
      local at, why = placed(case, output)
      if at == nil then
        return false, why
      end
      for _, pair in ipairs(case.expect.together or {}) do
        if at[pair[1]] ~= at[pair[2]] then
          return false, pair[1] .. " and " .. pair[2] .. " are apart"
        end
      end
      for _, pair in ipairs(case.expect.apart or {}) do
        if at[pair[1]] == at[pair[2]] then
          return false, pair[1] .. " and " .. pair[2] .. " are together"
        end
      end
      for _, pair in ipairs(case.expect.joins or {}) do
        if at[pair[1]] ~= pair[2] then
          return false, pair[1] .. " is not in " .. pair[2]
        end
      end
      return true
    end,
    requirements = function(case, output)
      local at, why = placed(case, output)
      if at == nil then
        return false, why
      end
      local known = {}
      for _, name in pairs(at) do
        known[name] = true
      end
      local facts = json.decode(case.input.task)
      if type(facts.existing_projects) == "table" then
        for _, p in ipairs(facts.existing_projects) do
          known[p.project] = true
        end
      end
      for _, r in ipairs(output.reply.requires) do
        if not known[r.from] or not known[r.to] or r.from == r.to or r.why == "" then
          return false, "a requirement of " .. r.to .. " by " .. r.from .. " cannot be used"
        end
        for from, needed in pairs(facts.declared_dependencies) do
          for _, to in ipairs(needed) do
            if at[from] == r.to and at[to] == r.from then
              return false, r.from .. " requiring " .. r.to .. " reverses a build file"
            end
          end
        end
      end
      return true
    end,
  },
}
