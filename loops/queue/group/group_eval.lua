-- The eval of the group bundle, on the whole backlog of evals/cases/queue/backlog/ and on the small graph with proposals in
-- loops/queue/testdata/proposals/. The cases hold the rows of `forma query record`, each with a brief.
--
-- The scorers check structure: every record in one group, the group sizes, choices among the options, and what each
-- group costs to undo. Whether the right records are together is judged against the key by `python3 -m evals queue`, not
-- here.
--
-- THE RECORDINGS ARE NOT A MODEL'S. testdata/group_eval/recordings.jsonl was made with `centurion eval --live --update`
-- against the stand-in loops/queue/testdata/claude, which answers from replies written by hand. They show the loop's shape,
-- the repair of a refused reply (the case `proposals`) included, and nothing about a model's judgment.
--
-- Each recording holds the queue skill's text, so a change to the skill makes them miss. Remake them with
-- `python3 loops/queue/testdata/record.py`.

local MAX_GROUP_RECORDS = 12
local RANK = { unstated = 0, cheap = 1, costly = 2, ["one-way"] = 3 }

local function by_id(case)
  local records = {}
  for _, record in ipairs(case.input.records) do
    records[record.id] = record
  end
  return records
end

return {
  grants = {
    {
      capability = "turn.call",
      limits = {
        vendors = { "claude" },
        models = { claude = { "sonnet" } },
        efforts = { claude = { "medium" } },
        max_budget_usd = 2,
        max_deadline_ms = 600000,
      },
    },
    -- The checkout this file is in, from testdata/group_eval/, so the eval reads the plugin's own skill.
    { capability = "workspace.read", limits = { repository = "../../../../.." } },
  },
  cases_from = { "cases/backlog.json", "cases/proposals.json" },
  scorers = {
    each_record_once = function(case, output)
      local records, seen, count = by_id(case), {}, 0
      for _, group in ipairs(output.groups) do
        for _, member in ipairs(group.records) do
          if records[member.id] == nil or seen[member.id] then
            return false, member.id .. " is not a record of the case, or is grouped twice"
          end
          seen[member.id] = true
          count = count + 1
        end
      end
      return count == #case.input.records, count .. " of " .. #case.input.records .. " records are grouped"
    end,
    sizes = function(_, output)
      for _, group in ipairs(output.groups) do
        if #group.records < 1 or #group.records > MAX_GROUP_RECORDS then
          return false, group.title .. " has " .. #group.records .. " records"
        end
      end
      return true, #output.groups .. " groups"
    end,
    stated = function(_, output)
      for at, group in ipairs(output.groups) do
        if group.title == "" or group.recommendation == "" then
          return false, "group " .. at .. " has no title or no recommendation"
        end
      end
      return true
    end,
    choices = function(case, output)
      local records = by_id(case)
      for _, group in ipairs(output.groups) do
        for _, member in ipairs(group.records) do
          local held = false
          for _, option in ipairs(records[member.id].options) do
            held = held or option == member.choice
          end
          if not held then
            return false, "the choice for " .. member.id .. " is not one of its options"
          end
        end
      end
      return true
    end,
    undo = function(case, output)
      local records = by_id(case)
      for _, group in ipairs(output.groups) do
        local worst = "unstated"
        for _, member in ipairs(group.records) do
          local undo = records[member.id].undo or "unstated"
          if RANK[undo] > RANK[worst] then
            worst = undo
          end
        end
        if group.undo ~= worst then
          return false, group.title .. " says " .. group.undo .. " and its records say " .. worst
        end
      end
      return true
    end,
  },
}
