/*
Copyright 2025 The HolyBitsLLC Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	ctrl "sigs.k8s.io/controller-runtime"

	"github.com/crossplane/crossplane-runtime/v2/pkg/controller"

	"github.com/holybitsllc/provider-homeassistant/internal/controller/area"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/assistpipeline"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/automation"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/config"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/counter"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/dashboard"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/devicelabel"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/devicesettings"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/energypreferences"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/entityexposure"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/entitylabel"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/entitysettings"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/exposenewentities"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/floor"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputboolean"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputbutton"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputdatetime"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputnumber"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputselect"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/inputtext"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/integration"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/integrationoptions"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/integrationsubentry"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/label"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/longlivedtoken"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/lovelaceresource"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/person"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/preferredassistpipeline"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/scene"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/schedule"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/script"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/timer"
	"github.com/holybitsllc/provider-homeassistant/internal/controller/user"
)

// Setup creates the ProviderConfig controllers and adds them to the manager.
func Setup(mgr ctrl.Manager, o controller.Options) error {
	return config.Setup(mgr, o)
}

// SetupGated registers all managed-resource controllers behind the safe-start
// gate so they only run once the corresponding CRDs are installed.
func SetupGated(mgr ctrl.Manager, o controller.Options) error {
	if err := Setup(mgr, o); err != nil {
		return err
	}
	for _, setup := range []func(ctrl.Manager, controller.Options) error{
		integration.SetupGated,
		integrationoptions.SetupGated,
		assistpipeline.SetupGated,
		preferredassistpipeline.SetupGated,
		entityexposure.SetupGated,
		user.SetupGated,
		area.SetupGated,
		longlivedtoken.SetupGated,
		entitysettings.SetupGated,
		devicesettings.SetupGated,
		floor.SetupGated,
		label.SetupGated,
		exposenewentities.SetupGated,
		integrationsubentry.SetupGated,
		inputboolean.SetupGated,
		inputbutton.SetupGated,
		inputdatetime.SetupGated,
		inputnumber.SetupGated,
		inputselect.SetupGated,
		inputtext.SetupGated,
		counter.SetupGated,
		timer.SetupGated,
		schedule.SetupGated,
		automation.SetupGated,
		script.SetupGated,
		scene.SetupGated,
		person.SetupGated,
		entitylabel.SetupGated,
		devicelabel.SetupGated,
		dashboard.SetupGated,
		lovelaceresource.SetupGated,
		energypreferences.SetupGated,
	} {
		if err := setup(mgr, o); err != nil {
			return err
		}
	}
	return nil
}
