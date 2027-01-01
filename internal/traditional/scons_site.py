def _gust_site():
    import os
    import shutil
    from SCons.Defaults import ConstructionEnvironment

    prefix = 'GUST_INTERNAL_TRAD_'
    root = os.environ[prefix + 'DIR']
    # Expose only the selected alias. Other tools can have a different
    # resolution (or be absent entirely) on an action's private PATH.
    aliases = {}
    for driver in ('cc', 'c++', 'gcc', 'g++', 'clang', 'clang++', 'aarch64-linux-gnu-gcc'):
        key = prefix + 'TOOL_' + driver.upper().replace('++', 'XX').replace('-', '_')
        if key not in os.environ:
            continue
        alias = os.path.join(root, driver + '.d')
        try:
            os.mkdir(alias)
            os.symlink('../' + driver, os.path.join(alias, driver))
        except OSError:
            continue
        aliases[driver] = (alias, key)

    def _gust_action(env, target, source, shell_env):
        path = shell_env.get('PATH')
        if not isinstance(path, str) or not path or len(source) != 1 or len(target) != 1:
            return shell_env
        if not str(target[0]).endswith(('.o', '.os')):
            return shell_env
        if any(k in shell_env for k in ('CCACHE_DISABLE', 'CCACHE_PREFIX', 'CCACHE_PREFIX_CPP', 'DISTCC_HOSTS')):
            return shell_env
        name = str(source[0])
        if name.endswith('.c'):
            driver = env.get('CC')
        elif name.endswith(('.C', '.cc', '.cpp', '.cxx')):
            driver = env.get('CXX')
        else:
            return shell_env
        if not isinstance(driver, str) or driver not in aliases:
            return shell_env
        alias, key = aliases[driver]
        selected = shutil.which(driver, path=path)
        if not selected or not os.path.isabs(selected):
            return shell_env
        if os.path.realpath(selected) != os.path.realpath(os.environ[key]):
            return shell_env
        for k in (key, prefix + 'C', prefix + 'C_TRACE', 'GUST_INTERNAL_CPP_SOCKET'):
            if k in os.environ:
                shell_env[k] = os.environ[k]
        shell_env[prefix + 'DIR'] = alias
        shell_env['PATH'] = alias + os.pathsep + path
        return shell_env

    ConstructionEnvironment.setdefault('SHELL_ENV_GENERATORS', [_gust_action])


_gust_site()
del _gust_site
