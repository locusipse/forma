-- The eval of the draft bundle, on the two small repositories of loops/extract/testdata/fixture: a case holds what
-- `forma extract-step task` gives of them, at each step of extract, and once with a person's correction and once after a
-- reply the program could not use.
--
-- The scorers check structure and facts: that every repository and path a reply names is in the facts it was given, that
-- what is required is there, that it proposes what is missing and nothing that exists, and that a choice the code leaves
-- open is asked. None checks wording. `forma extract-step check` has the last word.
--
-- THE RECORDINGS ARE NOT A MODEL'S. testdata/draft_eval/recordings.jsonl was made with `centurion eval --live --update`
-- against the stand-in loops/extract/testdata/claude, which answers from replies written by hand. They show the shape of
-- the workflow and nothing about what a model would draw.
--
-- Remake them with `python3 loops/extract/testdata/record.py`, after a change to the draft's text or to what a task holds.

local function last_name(dotted)
  local at = 0
  for i = 1, #dotted do
    if string.sub(dotted, i, i) == "." then
      at = i
    end
  end
  return string.sub(dotted, at + 1)
end

-- Every "repository:path" the task's facts list, and each repository whole.
local function places_of(task)
  local places = {}
  for _, repository in ipairs(task.facts.repositories) do
    places[repository.name .. ":"] = true
    for _, folder in ipairs(repository.folders) do
      places[repository.name .. ":" .. folder.path] = true
      for _, name in ipairs(folder.names or {}) do
        places[repository.name .. ":" .. (folder.path == "" and "" or folder.path .. "/") .. name] = true
      end
    end
  end
  return places
end

local function names_of(list, of)
  local names = {}
  for _, each in ipairs(list) do
    names[of(each.name)] = true
  end
  return names
end

local function same(name)
  return name
end

return {
  grants = {
    {
      capability = "turn.call",
      limits = {
        vendors = { "claude" },
        models = { claude = { "sonnet" } },
        efforts = { claude = { "medium" } },
        max_budget_usd = 1,
        max_deadline_ms = 600000,
      },
    },
  },
  cases_from = {
    "cases/atlas.json",
    "cases/atlas-corrected.json",
    "cases/atlas-repair.json",
    "cases/parts.json",
    "cases/features.json",
  },
  scorers = {
    completed = function(_, output)
      return output.outcome == "completed", output.outcome
    end,
    from_the_facts = function(case, output)
      local places = places_of(json.decode(case.input.task))
      for _, node in ipairs(output.reply.nodes) do
        if #node.code == 0 then
          return false, node.name .. " says no code"
        end
        for _, code in ipairs(node.code) do
          if not places[code.repository .. ":" .. code.path] then
            return false, code.repository .. ":" .. code.path .. " is not in the facts"
          end
        end
      end
      return true
    end,
    requires_what_is_there = function(case, output)
      local there = names_of(json.decode(case.input.task).existing, last_name)
      local proposed = names_of(output.reply.nodes, same)
      for _, node in ipairs(output.reply.nodes) do
        for _, needed in ipairs(node.requires) do
          if not there[needed.name] and not proposed[needed.name] then
            return false, node.name .. " requires " .. needed.name
          end
        end
      end
      return true
    end,
    what_is_missing = function(case, output)
      local there = names_of(json.decode(case.input.task).existing, last_name)
      local proposed = names_of(output.reply.nodes, same)
      for _, node in ipairs(output.reply.nodes) do
        if there[node.name] then
          return false, node.name .. " is there already"
        end
      end
      for _, name in ipairs(case.expect.nodes) do
        if not proposed[name] then
          return false, name .. " is not proposed"
        end
      end
      for _, name in ipairs(case.expect.absent or {}) do
        if proposed[name] then
          return false, name .. " is proposed after it was corrected"
        end
      end
      return true
    end,
    asks_what_is_open = function(case, output)
      return #output.reply.questions >= (case.expect.questions or 0), #output.reply.questions .. " questions"
    end,
  },
}
