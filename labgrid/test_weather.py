"""Check the embedded weather clock on the freshly flashed device."""


def test_weather_clock_before_pairing(shell):
    """Both styles must be usable without a weather source or network."""
    shell.run_check(
        "curl -fsS http://localhost:8080/screensaver/weather | grep -q 'id=\"weather\" hidden'"
    )
    shell.run_check(
        "curl -fsS http://localhost:8080/screensaver/clock | grep -q 'id=\"time\"'"
    )
    assert shell.run_check("curl -fsS http://localhost:8080/api/screensaver/weather") == ["null"]
