# Workspace Harness. Completion performs no network or repository operations.
complete -c wh -f
complete -c wh -n __fish_use_subcommand -a 'worktree add remove init attach workspaces discover scan projects context resolve suggestions dependencies ph adapter hook sync fingerprint launch clone bootstrap refresh doctor schedule main completion help'
complete -c wh -n __fish_use_subcommand -l help -d 'Show commands'
complete -c wh -n __fish_use_subcommand -l version -d 'Print version'
complete -c wh -n '__fish_seen_subcommand_from add remove' -l workspace -x -d 'Registered workspace ID'
complete -c wh -n '__fish_seen_subcommand_from add' -l remote -d 'Register without cloning'
complete -c wh -n '__fish_seen_subcommand_from add' -l id -x -d 'Project ID'
complete -c wh -n '__fish_seen_subcommand_from add' -l path -r -F -d 'Relative destination'
complete -c wh -n '__fish_seen_subcommand_from add' -l new-group -x -d 'Create a group'
complete -c wh -n '__fish_seen_subcommand_from add' -l description -x -d 'Short project description'
complete -c wh -n '__fish_seen_subcommand_from add' -l role -x -a 'frontend backend service library tool infrastructure' -d 'Project role'
complete -c wh -n '__fish_seen_subcommand_from remove' -l purge -d 'Permanently delete a verified checkout'
complete -c wh -n '__fish_seen_subcommand_from worktree add remove bootstrap refresh main adapter schedule sync' -l apply -d 'Apply changes'
complete -c wh -n '__fish_seen_subcommand_from worktree add remove bootstrap refresh main adapter schedule sync' -l dry-run -d 'Preview changes'
complete -c wh -n '__fish_seen_subcommand_from add context resolve dependencies projects' -l group -x -d 'Group ID'
complete -c wh -n '__fish_seen_subcommand_from context' -l startup -d 'Short startup context'
complete -c wh -n '__fish_seen_subcommand_from dependencies' -l reverse -d 'List dependents'
complete -c wh -n '__fish_seen_subcommand_from sync' -l rollback -x -d 'Restore journal ID'
complete -c wh -n '__fish_seen_subcommand_from schedule' -l refresh -d 'Refresh on schedule'
complete -c wh -n '__fish_seen_subcommand_from schedule adapter; and not __fish_seen_subcommand_from install remove' -a 'install remove'
complete -c wh -n '__fish_seen_subcommand_from adapter hook launch; and not __fish_seen_subcommand_from codex opencode' -a 'codex opencode'
complete -c wh -n '__fish_seen_subcommand_from main' -a 'all pin install remove'
complete -c wh -n '__fish_seen_subcommand_from ph' -a all
complete -c wh -n '__fish_seen_subcommand_from completion' -a fish
complete -c wh -n '__fish_seen_subcommand_from init attach clone fingerprint pin' -F
complete -c wh -n '__fish_seen_subcommand_from worktree add remove init attach workspaces discover scan projects context resolve suggestions dependencies ph adapter sync fingerprint clone bootstrap refresh doctor schedule main' -l json -d 'Machine-readable output'
complete -c wh -n '__fish_seen_subcommand_from worktree add remove workspaces discover scan projects context resolve suggestions dependencies ph sync bootstrap refresh doctor schedule main' -l cwd -r -F -d 'Resolve from directory'
complete -c wh -n '__fish_seen_subcommand_from worktree' -a 'trust add remove install uninstall'

complete -c wh -n '__fish_seen_subcommand_from worktree' -a 'enroll sweep report watch unwatch pin unpin checkpoint'
