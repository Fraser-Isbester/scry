# Customization: Aliases, Hotkeys, Views, Jumps, Plugins & Skins

## Command aliases

You can define your own command aliases (shortnames) to access your resources, in a file named `aliases.yaml` in `$XDG_CONFIG_HOME/scry` (or, for one context, in its directory under `$XDG_DATA_HOME/scry/clusters`).
An alias defines a pair alias:gvr. A gvr (Group/Version/Resource) is a fully qualified Kubernetes resource identifier. Here is an example of an alias file:

```yaml
# $XDG_CONFIG_HOME/scry/aliases.yaml
aliases:
  pp: v1/pods
  crb: rbac.authorization.k8s.io/v1/clusterrolebindings
  # You can also refer to another command alias...
  fred: pod fred app=blee # => view pods in namespace fred with labels matching app=blee
```

Using this aliases file, you can now type `:pp` or `:crb` or `:fred` to activate their respective commands.

## Hotkeys

Entering the command mode and typing a resource name or alias can be cumbersome for navigating through often used resources. Hotkeys let you define your own key combination to activate your favorite resource views.

You can also define context specific hotkeys, in `$XDG_DATA_HOME/scry/clusters/clusterX/contextY/hotkeys.yaml`.

To define hotkeys globally:

1. Create a file named `$XDG_CONFIG_HOME/scry/hotkeys.yaml`
2. Add the following to your `hotkeys.yaml`. You can use a resource name or short name to specify a command, i.e. the same as typing it while in command mode.

   ```yaml
   # $XDG_CONFIG_HOME/scry/hotkeys.yaml
   hotKeys:
     # Hitting Shift-0 navigates to your pod view
     shift-0:
       shortCut:    Shift-0
       description: Viewing pods
       command:     pods
     # Hitting Shift-1 navigates to your deployments
     shift-1:
       shortCut:    Shift-1
       description: View deployments
       command:     dp
     # Hitting Shift-S views the resources in the namespace of your current selection
     shift-s:
       shortCut:    Shift-S
       override:    true # => will override the default shortcut related action if set to true (default to false)
       description: Namespaced resources
       command:     "$RESOURCE_NAME $NAMESPACE"
       keepHistory: true # whether you can return to the previous view
   ```

Your custom hotkeys are listed in the help view `?`. The hotkeys file is reloaded automatically, so you can use your hotkeys as you define them.

You can choose any keyboard shortcut that makes sense to you, provided it is not part of the standard shortcuts list.

Environment variables can be referenced in hotkeys too. The available ones are listed in the [Plugins](#plugins) section.


## Custom Views

You can change which columns shows up for a given resource via custom views. To surface this feature, you will need to create a new configuration file, namely `$XDG_CONFIG_HOME/scry/views.yaml`. This file leverages GVR (Group/Version/Resource) to configure the associated table view columns. If no GVR is found for a view the default rendering will take over (ie what we have now). Going wide will add all the remaining columns that are available on the given resource after your custom columns. To boot, you can edit your views config file and tune your resources views live!

Use `version/resource` for resources in the core API group and
`group/version/resource` for resources in a named API group. For example,
pods use `v1/pods`, while mutating webhook configurations use
`admissionregistration.k8s.io/v1/mutatingwebhookconfigurations`.

You can specify json parse expressions to further customize your resources rendering.

The new column syntax is as follows:

> COLUMN_NAME<:json_parse_expression><|column_attributes>

Where `:json_parse_expression` represents an expression to pull a specific snippet out of the resource manifest.
Similar to `kubectl -o custom-columns` command. This expression is optional.

> Important: Columns must be valid YAML strings. Thus if your column definition contains non-alpha chars
> they must figure with either single/double quotes or escaped via `\`

> Note: Be sure to watch scry logs as any issues with the custom views specification are only surfaced in the logs.

Additionally, you can specify column attributes to further tailor the column rendering.
To use this you will need to add a `|` indicator followed by your rendering bits.
You can have one or more of the following attributes:

* `T` -> time column indicator
* `N` -> number column indicator
* `W` -> turns on wide column aka only shows while in wide mode. Defaults to the standard resource definition when present.
* `S` -> Ensures a column is visible and not wide. Overrides `wide` std resource definition if present.
* `H` -> Hides the column
* `L` -> Left align (default)
* `R` -> Right align

Here is a sample views configuration that customize a pods and services views.

```yaml
# $XDG_CONFIG_HOME/scry/views.yaml
views:
  v1/pods:
    columns:
      - AGE
      - NAMESPACE|WR                                     # => Specifies the NAMESPACE column to be right aligned and only visible while in wide mode
      - ZORG:.metadata.labels.fred\.io\.kubernetes\.blee # => extract fred.io.kubernetes.blee label into it's own column
      - BLEE:.metadata.annotations.blee|R                # => extract annotation blee into it's own column and right align it
      - NAME
      - IP
      - NODE
      - STATUS
      - READY
      - MEM/RL|S                                         # => Overrides std resource default wide attribute via `S` for `Show`
      - '%MEM/R|'                                        # => Note: column names with non alpha names need to be quoted as columns must be strings!

  v1/pods@fred:                                          # => Customize columns for a given resource and namespace
    columns:
      - AGE
      - NAME|WR

  v1/pods@kube*:                                         # => You can also specify a namespace using a regular expression
    columns:
      - NAME
      - AGE
      - LABELS

  cool-kid:                                              # => You can also reference a specific alias and display a custom view for it
    columns:
      - AGE
      - NAMESPACE|WR

  v1/services:
    columns:
      - AGE
      - NAMESPACE
      - NAME
      - TYPE
      - CLUSTER-IP

  admissionregistration.k8s.io/v1/mutatingwebhookconfigurations:
    columns:
      - NAME
      - WEBHOOKS|N
      - AGE
      - POLICY:.webhooks[*].failurePolicy
      - TIMEOUT:.webhooks[*].timeoutSeconds|N
```


---

## Resource Jumps

scry allows you to define custom jump shortcuts between Custom Resource Definitions (CRDs) and their related resources. This feature enables you to quickly jump from one CRD to its dependent or associated resources, similar to the built-in "jump to owner" behavior.

By default, scry provides built-in jumps for standard Kubernetes resources (e.g., Deployment → Pods, Node → Pods). With custom jumps, you can extend this behavior to your own CRDs.

To use this feature, create a configuration file at `$XDG_CONFIG_HOME/scry/jumps.yaml`. Ready-made rules are in [`jumps/`](jumps).

### Configuration Format

```yaml
# $XDG_CONFIG_HOME/scry/jumps.yaml
jumps:
  # Define jump from source GVR to target GVR
  "myoperator.io/v1/patchplans":
    targetGVR: "myoperator.io/v1/patchjobs"
    fieldSelector: "spec.patchPlanRef={{.metadata.name}}"
```

### Configuration Fields

* **Source GVR** (map key): The Group/Version/Resource of the source CRD in format `group/version/resource` or `version/resource` for core resources
* **targetGVR**: The target resource to jump to
* **labelSelector** (optional): Kubernetes label selector to filter target resources. Supports Go template syntax
* **fieldSelector** (optional): Kubernetes field selector to filter target resources. Supports Go template syntax
* **targetNamespace** (optional): Controls namespace behavior:
  * Empty (default): Use the source resource's namespace (or cluster-scoped if source is cluster-scoped)
  * `all`: View resources across all namespaces
  * `<namespace-name>`: Jump to a specific namespace
  * `{{.spec.field}}`: Use template expression to extract namespace from source resource

### Template Syntax

Both `labelSelector` and `fieldSelector` support Go template syntax to dynamically reference fields from the selected (source) resource. Any field of the source object can be used on the **value** side of a selector:

* `{{.metadata.name}}` - The resource name
* `{{.metadata.namespace}}` - The resource namespace
* `{{.metadata.labels.key}}` - A specific label value
* `{{.spec.fieldName}}` - Any field from the source resource spec
* `{{.status.field}}` - Any field from the source resource status

> **Note:** The template above only controls the selector *value* (the right-hand side, computed from the source resource). For label selectors, the *key* can be any label and is matched server side. For **field selectors**, scry applies the selector as a **local (client-side) filter** on the target resources, so the key may be any field path present in the target object (e.g. `metadata.name`, `spec.volumeName`), not just the API-selectable fields. This means field-selector jumps work even for resources whose fields are not server-side selectable. Field values are compared as strings, and the path is matched against the target object's manifest. For background on which fields the API server itself treats as selectable, see the Kubernetes docs on [CRD selectable fields](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#crd-selectable-fields).

### Examples

#### Jump from ArgoCD Application to Deployments

```yaml
jumps:
  "argoproj.io/v1alpha1/applications":
    targetGVR: "apps/v1/deployments"
    labelSelector: "app.kubernetes.io/instance={{.metadata.name}}"
```

#### Jump from Karpenter NodePool to Nodes

```yaml
jumps:
  "karpenter.sh/v1/nodepools":
    targetGVR: "v1/nodes"
    labelSelector: "karpenter.sh/nodepool={{.metadata.name}}"
    targetNamespace: "all"  # Nodes are cluster-scoped
```

### How It Works

1. When viewing a resource that has a custom jump rule defined
2. Pressing `Enter` on a selected item will:
   - Apply the template expressions using the selected resource's data
   - Jump to the target resource view with filters applied
   - Automatically apply the label/field selectors to show only related resources
   - Adjust the namespace context as configured

3. If no custom jump is defined, the default behavior applies (describe view or built-in jump)


## Plugins

scry allows you to extend your command line and tooling by defining your very own cluster commands via plugins.
scry looks at `$XDG_CONFIG_HOME/scry/plugins.yaml` and, for the active context, at `$XDG_DATA_HOME/scry/clusters/<cluster>/<context>/plugins.yaml`. It also scans the following directories for additional plugins:

* `$XDG_CONFIG_HOME/scry/plugins`
* `$XDG_DATA_HOME/scry/plugins`
* `$XDG_DATA_DIRS/scry/plugins`

The plugin file content can be either a single plugin snippet, a collections of snippets or a complete plugins definition (see examples below...).

A plugin is defined as follows:

* Shortcut option represents the key combination a user would type to activate the plugin. Valid values are [a-z], Shift-[A-Z], Ctrl-[A-Z].
* Override option make that the default action related to the shortcut will be overridden by the plugin
* Confirm option (when enabled) lets you see the command that is going to be executed and gives you an option to confirm or prevent execution. It defaults to on for a plugin that defines inputs, off otherwise
* Description will be printed next to the shortcut in the scry menu
* Scopes defines a collection of resources names/short-names for the views associated with the plugin. You can specify `all` to provide this shortcut for all views.
* Command represents ad-hoc commands the plugin runs upon activation
* Background specifies whether or not the command runs in the background
* Args specifies the various arguments that should apply to the command above
* OverwriteOutput boolean option allows plugin developers to provide custom messages on plugin stdout execution.
* Dangerous boolean option enables disabling the plugin when read-only mode is set.
* Inputs defines a list of input fields to prompt the user for before executing the plugin (see below)

#### Plugin Inputs

Plugins can define input fields that prompt users for values before execution. This is useful when you need dynamic values like replica counts, environment variables, or profile selections. A maximum of 5 inputs per plugin is allowed.

Each input has the following properties:

* `name` (required) -- the input identifier used to reference the value in args as `$INPUT_<NAME>` (uppercase)
* `label` -- the label shown to the user in the input dialog
* `type` (required) -- the input type: `string`, `number`, `bool`, or `dropdown`
* `required` -- when true, the user must provide a value before the plugin can execute
* `default` -- a default value pre-filled in the input field (must be a valid option for `dropdown`, `"true"`/`"false"` for `bool`, or a valid number for `number`)
* `options` -- for `dropdown` type only, defines the list of available choices

Input values are available in plugin args using the format `$INPUT_<NAME>` where `<NAME>` is the uppercase version of the input name.

**Input Types:**

| Type | Description | UI Element |
|------|-------------|------------|
| `string` | Free-form text input | Text field |
| `number` | Numeric input (integers and floats) | Text field with numeric validation |
| `bool` | Boolean toggle | Checkbox |
| `dropdown` | Selection from predefined options | Dropdown menu |

**Example:**

```yaml
plugins:
  demo-inputs:
    shortCut: Ctrl-Y
    description: Demo all input types
    scopes:
      - po
    command: bash
    args:
      - -c
      - >-
        echo "Pod: $NAME in $NAMESPACE ($CONTEXT)" &&
        echo "message=$INPUT_MESSAGE count=$INPUT_COUNT enabled=$INPUT_ENABLED env=$INPUT_ENVIRONMENT" &&
        read -p "Press Enter to return to scry..."
    inputs:
      - name: message
        label: Enter a message
        type: string
        required: true
        default: hello world
      - name: count
        label: Enter a number
        type: number
        default: 3
      - name: enabled
        label: Enable feature
        type: bool
        default: true
      - name: environment
        label: Select environment
        type: dropdown
        default: staging
        options: [development, staging, production]
```

For a real-world example of plugin inputs, see [pvc-resize.yaml](plugins/pvc-resize.yaml) which prompts the user for a new PVC size before resizing. More plugins are in [`plugins/`](plugins).

scry does provide additional environment variables for you to customize your plugins arguments. Currently, the available environment variables are as follows:

* `$RESOURCE_GROUP` -- the selected resource group
* `$RESOURCE_VERSION` -- the selected resource api version
* `$RESOURCE_NAME` -- the selected resource name
* `$NAMESPACE` -- the selected resource namespace
* `$NAME` -- the selected resource name
* `$CONTAINER` -- the current container if applicable
* `$FILTER` -- the current filter if any
* `$KUBECONFIG` -- the KubeConfig location.
* `$CLUSTER` the active cluster name
* `$CONTEXT` the active context name
* `$USER` the active user
* `$GROUPS` the active groups
* `$POD` while in a container view
* `$COL-<RESOURCE_COLUMN_NAME>` use a given column name for a viewed resource. Must be prefixed by `COL-`!

Curly braces can be used to embed an environment variable inside another string, or if the column name contains special characters. (e.g. `${NAME}-example` or `${COL-%CPU/L}`)

### Plugin Examples

Define several plugins and host them in a single file. These can live in the scry root config so that they are available on any cluster. Additionally, you can define cluster/context specific plugins for your clusters of choice by adding a `clusters/clusterA/contextB/plugins.yaml` file under `$XDG_DATA_HOME/scry`.

The following defines a plugin for viewing logs on a selected pod using `ctrl-l` as shortcut.

```yaml
# Define several plugins in a single file in the scry root configuration
# $XDG_CONFIG_HOME/scry/plugins.yaml
plugins:
  # Defines a plugin to provide a `ctrl-l` shortcut to tail the logs while in pod view.
  fred:
    shortCut: Ctrl-L
    override: false
    overwriteOutput: false
    confirm: false
    dangerous: false
    description: Pod logs
    scopes:
    - pods
    command: kubectl
    background: false
    args:
    - logs
    - -f
    - $NAME
    - -n
    - $NAMESPACE
    - --context
    - $CONTEXT
```

Similarly you can define the plugin above in a directory using either a file per plugin or several plugins per files as follow...

The following defines two plugins namely fred and zorg.

```yaml
# Multiple plugins in a single file...
# Loads plugins fred and zorg
# $XDG_DATA_HOME/scry/plugins/misc-plugins/blee.yaml
fred:
  shortCut: Shift-B
  description: Bozo
  scopes:
  - deploy
  command: bozo

zorg:
  shortCut: Shift-Z
  description: Pod logs
  scopes:
  - svc
  command: zorg
```

Lastly you can define plugin snippets in their own file. The snippet will be named from the file name. In this case, we define a `bozo` plugin using a plugin snippet.

```yaml
# $XDG_DATA_HOME/scry/plugins/schtuff/bozo.yaml
shortCut: Shift-B
description: Bozo
scopes:
- deploy
command: bozo
```


## Skins

Skins are YAML files that change the scry presentation layer. By default, scry uses its built-in dark-navy palette ([`skins/scry.yaml`](skins/scry.yaml)), defined in [`assets/design/DESIGN.md`](assets/design/DESIGN.md). See the [`skins`](skins) directory for more examples, or browse the [skin gallery](SKINS.md).

You can set a default skin with the `scry.ui.skin` attribute. You can also change the skin per context: set a `skin` field in the context config, e.g. `skin: dracula` (just the name of the skin file without the extension), and copy `skins/dracula.yaml` to the `$XDG_CONFIG_HOME/scry/skins/` directory. You can also pick the skin by setting `SCRY_SKIN` in the environment, e.g. `export SCRY_SKIN="dracula"`.

In the case where your cluster spans several contexts, you can add a skin context configuration to your context configuration.
This is a collection of {context_name, skin} tuples (see the example below)

Colors can be defined by name or using a hex representation. A color named `default` indicates a transparent background, which preserves your terminal background color.

Custom header logos use a fixed area of 26 terminal columns and six art rows, with a
status row underneath. Extra columns and lines are clipped from the right and
bottom; tabs expand to four spaces and bracketed text is displayed literally.
Context logos override `scry.ui.logo`; an empty or whitespace-only context logo
falls back to the global logo, and an empty global logo uses the stock art.
Stock and custom logos use the same layout; logo configuration does not resize
the resource view, prompt, or footer.

To skin a specific context, give its configuration file a `skin` (the name of a file in your skins directory) and, if you want, a `logo`:

```yaml
# $XDG_DATA_HOME/scry/clusters/clusterX/contextY/config.yaml
scry:
  cluster: clusterX
  skin: scry
  logo: |
    PROD
    CLUSTER
```

The default skin for all contexts is `scry.ui.skin` in the root configuration (see [Configuration](#configuration)).

A skin file has `scry:` as its root key, with sections such as `body`, `prompt`, `info`, `dialog`, `frame` (`border`, `menu`, `crumbs`, `status`, `title`) and `views` (`table`, `yaml`, `logs`...). [`skins/scry.yaml`](skins/scry.yaml) is the complete reference; copy a skin and edit it.
