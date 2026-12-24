// For a fresh, isolated Jenkins home only. No existing installation is read.
import jenkins.model.Jenkins
import hudson.model.*
import hudson.security.*
import hudson.tasks.*

def j = Jenkins.get()
if (!j.items.empty || !new File('/run/pilot/isolated').isFile()) {
    throw new IllegalStateException('Expected empty rehearsal instance')
}
def realm = new HudsonPrivateSecurityRealm(false)
realm.createAccount('fixture', new File('/run/pilot/login').text.trim())
j.securityRealm = realm
def auth = new FullControlOnceLoggedInAuthorizationStrategy()
auth.allowAnonymousRead = false
j.authorizationStrategy = auth
j.numExecutors = 1
j.save()

['site-check', 'catalog-package'].each { name ->
    def job = j.createProject(FreeStyleProject, name)
    def cross = name == 'catalog-package'
    if (cross) {
        job.addProperty(new ParametersDefinitionProperty(
            new StringParameterDefinition('FLAVOR', 'canary', 'Public build flavor'),
            new BooleanParameterDefinition('VERBOSE', true, 'Public output mode')))
    }
    def build = '''#!/bin/sh
set -eu
sha=$(cat "/run/pilot/$JOB_NAME.commit")
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
git clone --quiet --no-checkout "http://p4-git:3000/drill/$JOB_NAME.git" "$work/src"
git -C "$work/src" checkout --quiet --detach "$sha"
test "$(git -C "$work/src" rev-parse HEAD)" = "$sha"
printf '%s\\n' "$sha" >commit.txt
sh "$work/src/build.sh" "$work/src" >product.txt
test -s product.txt
'''
    if (cross) {
        build += '''
test "$FLAVOR" = canary && test "$VERBOSE" = true
grep -Fx 'A catalog-ready canary true' product.txt
target=$(cat /run/pilot/target)
ssh -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/run/pilot/known_hosts -i /run/pilot/key "legacy@$target" <product.txt
'''
    } else {
        build += "grep -Fx '<title>site-ready</title>' product.txt\n"
    }
    job.buildersList.add(new Shell(build))
    job.publishersList.add(new ArtifactArchiver('product.txt,commit.txt'))
    job.save()
    job.makeDisabled(true)
}
