Recorded clips for `tests/wakeword.nix`, in any format sox reads (WAV is
easiest). The file name says what the check expects:

- `<wake_word_id>-<anything>.wav`, e.g. `okay_nabu-kitchen-2m.wav`: detected
  exactly once, as that wake word.
- `negative-<anything>.wav`: no detection at all.

Keep them short and only commit audio you recorded yourself or may
redistribute.
