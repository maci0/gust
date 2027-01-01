def _gust_site():
    import json
    import os
    import shutil
    import sys
    from SCons import Defaults

    prefix = 'GUST_INTERNAL_TRAD_'
    root = os.environ[prefix + 'DIR']
    socket = os.environ[prefix + 'SCONS_SOCKET']

    def delegate(shell_env, reason):
        if os.environ[prefix + 'SCONS_JSON'] == 'true':
            sys.stderr.write(json.dumps(dict(event='pass', command='scons', reason=reason)) + '\n')
        elif prefix + 'C_TRACE' in os.environ:
            sys.stderr.write('gust: scons    ' + reason + '\n')
        return shell_env

    def matches(driver, path, original):
        selected = shutil.which(driver, path=path)
        if not selected or not os.path.isabs(selected):
            return False
        # /bin may alias /usr/bin. A project symlink in another directory
        # still owns its driver name and relative toolchain search paths.
        return os.path.realpath(os.path.dirname(selected)) == os.path.realpath(os.path.dirname(original))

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
        name = str(source[0])
        if name.endswith('.c'):
            var = 'CC'
        elif name.endswith(('.C', '.cc', '.cpp', '.cxx')):
            var = 'CXX'
        else:
            return shell_env
        if any(k in shell_env for k in ('CCACHE_DISABLE', 'CCACHE_PREFIX', 'CCACHE_PREFIX_CPP', 'DISTCC_HOSTS')):
            return delegate(shell_env, 'project wrapper settings')
        if not socket and not matches('ccache', path, os.environ[prefix + 'C']):
            return delegate(shell_env, 'ccache unavailable on action PATH')
        shared = str(target[0]).endswith('.os')
        builder = env.get('BUILDERS', {}).get('SharedObject' if shared else 'Object')
        action = getattr(builder, 'action', None)
        suffixes = getattr(action, 'generator', None)
        stock = (Defaults.ShCAction if shared else Defaults.CAction) if var == 'CC' else (
            Defaults.ShCXXAction if shared else Defaults.CXXAction)
        if (not isinstance(suffixes, dict) or suffixes.get(os.path.splitext(name)[1]) is not stock
                or getattr(getattr(target[0], 'builder', None), 'action', None) is not action):
            return delegate(shell_env, 'custom object builder')
        actions = target[0].get_executor().get_action_list()
        if len(actions) != 1 or actions[0] is not action:
            return delegate(shell_env, 'custom object actions')
        compiler = 'SH' + var if shared else var
        command = env.get(compiler + 'COM')
        if not isinstance(command, str) or not command.startswith('$' + compiler + ' '):
            return delegate(shell_env, 'custom compiler command')
        driver = env.get(compiler)
        if shared and driver == '$' + var:
            driver = env.get(var)
        if not isinstance(driver, str) or driver not in aliases:
            return delegate(shell_env, 'explicit or unsupported driver')
        alias, key = aliases[driver]
        if not matches(driver, path, os.environ[key]):
            return delegate(shell_env, 'project compiler search path')
        for k in (key, prefix + 'C', prefix + 'C_TRACE', prefix + 'SET_CCACHE_PREFIX',
                  prefix + 'SET_CCACHE_PREFIX_CPP', prefix + 'SET_CCACHE_REMOTE_STORAGE'):
            if k in os.environ:
                shell_env[k] = os.environ[k]
        if socket:
            shell_env['GUST_INTERNAL_CPP_SOCKET'] = socket
        shell_env[prefix + 'DIR'] = alias
        shell_env['PATH'] = alias + os.pathsep + path
        return shell_env

    Defaults.ConstructionEnvironment.setdefault('SHELL_ENV_GENERATORS', [_gust_action])


_gust_site()
del _gust_site
