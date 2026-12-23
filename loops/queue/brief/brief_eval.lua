-- The eval of the brief bundle, on records of three graphs: the backlog in evals/cases/queue/backlog/, and in
-- loops/queue/testdata/ a small one with proposals and one with decisions. The cases hold their rows as `forma query record` gives them.
--
-- The scorers check structure (one brief for each record, in order, within the skill's length, a choice that is one of
-- the record's options, decisions that the record was given) and facts: each brief names something its record is about. None checks wording, or whether a choice
-- is a good one.
--
-- THE RECORDINGS ARE NOT A MODEL'S. testdata/brief_eval/recordings.jsonl was made with `centurion eval --live --update`
-- against the stand-in loops/queue/testdata/claude, which answers from replies written by hand. They show the loop's shape,
-- the repair of a refused reply (the cases `proposals` and `decisions`) included, and nothing about a model's judgment.
--
-- Each recording holds the queue skill's text, so a change to the skill makes them miss. Remake them with
-- `python3 loops/queue/testdata/record.py`.

local MAX_BRIEF_BYTES = 700
-- The skill asks for 90 words; counting is the model's weak side, so a brief a little over still holds.
local MAX_BRIEF_WORDS = 110

-- The sandbox has no string patterns, so these two compare characters.

-- The set of the words in a text, in lower case. A fact is matched as a whole word: `id` is not in "Decides".
local LETTERS = "abcdefghijklmnopqrstuvwxyz0123456789"
local function vocabulary(text)
  local letter, found, word = {}, {}, ""
  for at = 1, #LETTERS do
    letter[string.sub(LETTERS, at, at)] = true
  end
  for at = 1, #text do
    local c = string.lower(string.sub(text, at, at))
    if letter[c] then
      word = word .. c
    else
      found[word] = true
      word = ""
    end
  end
  found[word] = true
  return found
end

local function words(text)
  local count, inside = 0, false
  for at = 1, #text do
    local c = string.sub(text, at, at)
    local space = c == " " or c == "\n" or c == "\t"
    if not space and not inside then
      count = count + 1
    end
    inside = not space
  end
  return count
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
        max_deadline_ms = 300000,
      },
    },
    -- The checkout this file is in, from testdata/brief_eval/, so the eval reads the plugin's own skill.
    { capability = "workspace.read", limits = { repository = "../../../../.." } },
  },
  cases_from = {
    "cases/one-record.json",
    "cases/first-batch.json",
    "cases/storage-batch.json",
    "cases/proposals.json",
    "cases/decisions.json",
  },
  scorers = {
    one_each = function(case, output)
      local records = case.input.records
      if #output.briefs ~= #records then
        return false, #output.briefs .. " briefs for " .. #records .. " records"
      end
      for at, record in ipairs(records) do
        if output.briefs[at].id ~= record.id then
          return false, "brief " .. at .. " is not of " .. record.name
        end
      end
      return true
    end,
    length = function(_, output)
      for _, each in ipairs(output.briefs) do
        if each.brief == "" or #each.brief > MAX_BRIEF_BYTES or words(each.brief) > MAX_BRIEF_WORDS then
          return false, "the brief of " .. each.id .. " has " .. words(each.brief) .. " words and " .. #each.brief .. " bytes"
        end
      end
      return true
    end,
    about_its_record = function(case, output)
      for _, each in ipairs(output.briefs) do
        local held, said = false, vocabulary(each.brief)
        for _, fact in ipairs(case.expect.facts[each.id]) do
          held = held or said[fact] == true
        end
        if not held then
          return false, "the brief of " .. each.id .. " names nothing of its record"
        end
      end
      return true
    end,
    choices = function(case, output)
      for at, record in ipairs(case.input.records) do
        local held = false
        for _, option in ipairs(record.options) do
          held = held or option == output.briefs[at].choice
        end
        if not held then
          return false, "the choice for " .. record.name .. " is not one of its options"
        end
      end
      return true
    end,
    -- A choice that follows no decision has no "follows", and one that follows any has just those the case expects.
    follows = function(case, output)
      for _, each in ipairs(output.briefs) do
        local expected = (case.expect.follows or {})[each.id]
        if (each.follows == nil) ~= (expected == nil) or #(each.follows or {}) ~= #(expected or {}) then
          return false, "the choice for " .. each.id .. " follows " .. #(each.follows or {}) .. " decisions"
        end
        for at, id in ipairs(expected or {}) do
          if each.follows[at] ~= id then
            return false, "the choice for " .. each.id .. " follows " .. each.follows[at]
          end
        end
      end
      return true
    end,
    skill_named = function(_, output)
      return #output.skill_sha256 == 64
    end,
  },
}
